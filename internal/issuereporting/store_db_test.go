package issuereporting

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testPool connects to the migrated test database (go run ./cmd/bloem-testdb).
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("SILO_REQUIRE_TEST_DATABASE") == "1" {
			t.Fatal("SILO_TEST_DATABASE_URL is required")
		}
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedOrganization(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, int) {
	t.Helper()
	ctx := context.Background()
	name := "issue-reporting-" + uuid.NewString()[:8]
	var owner int
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, email, password_hash, role, enabled)
		VALUES ($1, $2, 'x', 'admin', true) RETURNING id`, name, name+"@example.test").Scan(&owner); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	var org uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO organizations (slug, name, status, owner_account_id) VALUES ($1, $1, 'active', $2) RETURNING id`,
		name, owner).Scan(&org); err != nil {
		t.Fatalf("seed organization: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, owner)
	})
	return org, owner
}

func TestOrganizationIssueReportingDB(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	store := NewStore(pool)
	org, actor := seedOrganization(t, pool)

	if enabled, err := store.Enabled(ctx, org); err != nil || !enabled {
		t.Fatalf("never set: enabled=%v err=%v, want on", enabled, err)
	}
	if err := store.Set(ctx, org, false, actor); err != nil {
		t.Fatal(err)
	}
	if enabled, err := store.Enabled(ctx, org); err != nil || enabled {
		t.Fatalf("turned off: enabled=%v err=%v, want off", enabled, err)
	}
	if err := store.Set(ctx, org, true, actor); err != nil {
		t.Fatal(err)
	}
	if enabled, err := store.Enabled(ctx, org); err != nil || !enabled {
		t.Fatalf("turned on again: enabled=%v err=%v, want on", enabled, err)
	}
	var by *int
	if err := pool.QueryRow(ctx, `SELECT updated_by_account_id FROM bloem_organization_issue_reporting WHERE organization_id = $1`, org).Scan(&by); err != nil || by == nil || *by != actor {
		t.Fatalf("updated_by = %v (err %v), want %d", by, err, actor)
	}
	if err := store.Set(ctx, uuid.New(), false, actor); !errors.Is(err, ErrOrganizationNotFound) {
		t.Fatalf("unknown organization: err = %v, want ErrOrganizationNotFound", err)
	}
}
