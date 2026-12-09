package tenancy_test

import (
	"testing"
)

// The trigger that ends a profile's Jellyfin sessions when its PIN is set or
// changed (migration ..._end_jellycompat_sessions_on_pin_change.sql) must accept
// upstream Silo's profile writes while switching is enabled: Silo's PIN update
// succeeds and the profile's stored Jellyfin sessions are gone afterwards.
func TestSwitchableSiloPINChangeEndsCompatSessions(t *testing.T) {
	ctx, pool, user, _ := switchablePool(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	siloCreateProfileTx(t, ctx, tx, user, "u1-pin")
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit silo profile: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO jellycompat_sessions (
			token, username, account_username, profile_id, profile_name, pseudo_user_id, streamapp_user_id,
			streamapp_access_token, streamapp_refresh_token, streamapp_token_expiry, expires_at
		) VALUES ('u1-pin-session', 'u1', 'u1', 'u1-pin', 'Main', gen_random_uuid(), $1,
		          'access', 'refresh', now() + interval '1 hour', now() + interval '1 day')`, user); err != nil {
		t.Fatalf("store jellyfin session: %v", err)
	}

	// Upstream Silo's profile update (internal/userstore/pgstore/profiles.go in Silo).
	if _, err := pool.Exec(ctx, `UPDATE user_profiles SET pin_hash = 'silo-hash', updated_at = now() WHERE id = 'u1-pin' AND user_id = $1`, user); err != nil {
		t.Fatalf("silo sets a PIN: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jellycompat_sessions WHERE profile_id = 'u1-pin'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("jellyfin sessions after silo set the PIN = %d, want 0", left)
	}
}
