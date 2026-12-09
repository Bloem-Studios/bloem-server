package webhooksync

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/historyimport"
	"github.com/Silo-Server/silo-server/internal/secret"
	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
)

// A delivery for an item the mapped profile may not open is logged exactly as
// one for an ID the catalog lacks: unmatched, with no item or title for the
// event log and no watch state written (2026-12-09 audit).
func TestWebhookTreatsItemOutsideProfileAccessAsUnmatchedDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secret.New([]byte("synthetic-webhook-sync-test-key-material"))
	if err != nil {
		t.Fatal(err)
	}
	stores := pgstore.NewPostgresProvider(pool)
	svc := NewService(NewRepository(pool, cipher), historyimport.NewRepository(pool, cipher), stores)

	suffix := uuid.NewString()
	var userID int
	if err := pool.QueryRow(ctx, `INSERT INTO users(username,role) VALUES($1,'user') RETURNING id`, "webhook-scope-"+suffix).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	hidden, open := "webhook-scope-hidden-"+suffix, "webhook-scope-open-"+suffix
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_items WHERE content_id = ANY($1)`, []string{hidden, open})
	})
	profileID := uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO user_profiles(id,user_id,name) VALUES($1,$2,'Viewer')`, []any{profileID, userID}},
		{`INSERT INTO media_items(content_id,type,title,status,tmdb_id) VALUES($1,'movie','Hidden Title','matched',$1),($2,'movie','Open Title','matched',$2)`, []any{hidden, open}},
		{`INSERT INTO webhook_sync_connections(id,user_id,provider,webhook_secret) VALUES($1,$2,$3,$4)`, []any{suffix, userID, ProviderJellyfin, suffix}},
		{`INSERT INTO webhook_sync_profile_mappings(connection_id,external_user_id,external_user_name,silo_profile_id) VALUES($1,'external-user','Viewer',$2)`, []any{suffix, profileID}},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatalf("%s: %v", stmt.sql, err)
		}
	}
	var resolvedFor string
	svc.SetProfileAccess(func(_ context.Context, user int, profile string) (historyimport.ContentAccess, error) {
		resolvedFor = fmt.Sprintf("%d/%s", user, profile)
		return func(_ context.Context, ids []string) (map[string]bool, error) {
			allowed := map[string]bool{}
			for _, id := range ids {
				allowed[id] = id != hidden
			}
			return allowed, nil
		}, nil
	})

	deliver := func(tmdbID string) *ProcessWebhookResult {
		t.Helper()
		body := fmt.Sprintf(`{
			"notification_type": "UserDataSaved",
			"timestamp": %q,
			"user": { "id": "external-user", "name": "Viewer" },
			"item": { "id": %q, "type": "Movie", "name": "Movie", "provider_ids": { "tmdb": %q } },
			"user_data": { "save_reason": "TogglePlayed", "played": true }
		}`, time.Date(2026, 4, 7, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano), "item-"+tmdbID, tmdbID)
		req := httptest.NewRequest("POST", "/webhook", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		result, err := svc.ProcessWebhookBounded(ctx, suffix, req, 1<<20)
		if err != nil {
			t.Fatalf("deliver %s: %v", tmdbID, err)
		}
		return result
	}

	absent := deliver("webhook-scope-absent-" + suffix)
	got := deliver(hidden)
	if got.Outcome != OutcomeUnmatched || got.Outcome != absent.Outcome || got.Summary != absent.Summary {
		t.Fatalf("inaccessible item: outcome %q (%s), want it to read as an absent ID: %q (%s)", got.Outcome, got.Summary, absent.Outcome, absent.Summary)
	}
	if got.MatchedMediaItemID != "" || got.MatchedMediaItemTitle != "" {
		t.Fatalf("inaccessible item reported as %q %q, want no item or title", got.MatchedMediaItemID, got.MatchedMediaItemTitle)
	}
	if resolvedFor != fmt.Sprintf("%d/%s", userID, profileID) {
		t.Fatalf("access resolved for %q, want the mapped profile %d/%s", resolvedFor, userID, profileID)
	}
	if allowed := deliver(open); allowed.Outcome != OutcomeApplied || allowed.MatchedMediaItemID != open {
		t.Fatalf("accessible item: outcome %q (%s) item %q, want applied", allowed.Outcome, allowed.Summary, allowed.MatchedMediaItemID)
	}

	store, err := stores.ForUser(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if progress, err := store.GetProgress(ctx, profileID, hidden); err != nil || progress != nil {
		t.Fatalf("progress for the inaccessible item: %+v, err %v; want none", progress, err)
	}
	if progress, err := store.GetProgress(ctx, profileID, open); err != nil || progress == nil || !progress.Completed {
		t.Fatalf("progress for the accessible item: %+v, err %v; want completed", progress, err)
	}
}
