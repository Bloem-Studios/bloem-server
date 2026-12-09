package jellycompat

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/secret"
)

// A Jellyfin sign-in checks the profile's PIN only once. Changing the PIN, or
// giving a profile its first PIN, ends that profile's Jellyfin sessions on
// every replica (migration ..._end_jellycompat_sessions_on_pin_change.sql),
// whoever writes pin_hash. Clearing a PIN, and other profiles' sessions, are
// left alone.
func TestCompatSessionsEndWhenProfilePINChangesPostgres(t *testing.T) {
	pool, suffix := jellyfin12CompatPool(t)
	ctx := context.Background()
	user, err := auth.NewUserRepository(pool).Create(ctx, models.CreateUserInput{Username: fmt.Sprintf("jfpin-%d", suffix),
		Email: fmt.Sprintf("jfpin-%d@example.test", suffix), Password: "correct horse battery", Role: models.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID) })
	profile := func(name string) string { return fmt.Sprintf("jfpin-%d-%s", suffix, name) }
	changed, firstPIN, cleared, other := profile("changed"), profile("first"), profile("cleared"), profile("other")
	for _, p := range []struct{ id, pin string }{{changed, "old-hash"}, {firstPIN, ""}, {cleared, "set-hash"}, {other, "other-hash"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (id, user_id, name, pin_hash) VALUES ($1, $2, $1, $3)`, p.id, user.ID, p.pin); err != nil {
			t.Fatal(err)
		}
	}

	cipher, err := secret.New([]byte("jellycompat-pin-change-test-key-0123456"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	store := NewPersistentSessionStore(24*time.Hour, func() time.Time { return now }, NewSessionRepository(pool, cipher))
	token := func(profileID string) string { return "jfpin-token-" + profileID }
	// A stored session names its login session through its refresh token.
	refresh, err := auth.NewJWTService("jellycompat-pin-change-test-secret-012345", time.Hour, 24*time.Hour).GenerateRefreshToken(user.ID, models.RoleUser, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{changed, firstPIN, cleared, other} {
		if err := store.Put(Session{Token: token(p), StreamAppUserID: user.ID, ProfileID: p, PseudoUserID: uuid.New(),
			StreamAppAccessToken: "access", StreamAppRefreshToken: refresh, StreamAppTokenExpiry: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Lookup(ctx, token(p)); err != nil {
			t.Fatalf("session for %s before the PIN edits: %v", p, err)
		}
	}

	for _, edit := range []struct{ id, pin string }{{changed, "new-hash"}, {firstPIN, "first-hash"}, {cleared, ""}} {
		if _, err := pool.Exec(ctx, `UPDATE user_profiles SET pin_hash = $1 WHERE id = $2`, edit.pin, edit.id); err != nil {
			t.Fatal(err)
		}
	}
	// Editing another field leaves the sessions alone.
	if _, err := pool.Exec(ctx, `UPDATE user_profiles SET name = 'Renamed' WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{changed, firstPIN} {
		if _, err := store.Lookup(ctx, token(p)); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("session for %s after its PIN changed = %v, want ErrSessionNotFound", p, err)
		}
	}
	for _, p := range []string{cleared, other} {
		if _, err := store.Lookup(ctx, token(p)); err != nil {
			t.Fatalf("session for %s = %v, want it kept", p, err)
		}
	}
}
