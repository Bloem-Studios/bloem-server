package passwordreset

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// accountOrganization names the account's membership organization, and the
// default organization (the platform's own presentation) for an account with
// none.
func TestAccountOrganizationDB(t *testing.T) {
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
	suffix := fmt.Sprintf("reset-org-%d", time.Now().UnixNano())

	var member, loner int
	for _, target := range []*int{&member, &loner} {
		name := fmt.Sprintf("%s-%p", suffix, target)
		if err := pool.QueryRow(ctx, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $2, 'hash', 'user') RETURNING id`, name, name+"@example.test").Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	var org uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (slug, name, status) VALUES ($1, $1, 'initializing') RETURNING id`, suffix).Scan(&org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM organization_memberships WHERE account_id = ANY($1)`, []int{member, loner})
		_, _ = pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, org)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, []int{member, loner})
	})
	if _, err := pool.Exec(ctx, `DELETE FROM organization_memberships WHERE account_id = ANY($1)`, []int{member, loner}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization_memberships (organization_id, account_id, status, legacy_role) VALUES ($1, $2, 'active', 'user')`, org, member); err != nil {
		t.Fatal(err)
	}
	var defaultOrg uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM organizations WHERE is_default`).Scan(&defaultOrg); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(pool)
	if got, err := repo.accountOrganization(ctx, member); err != nil || got != org {
		t.Fatalf("member: %s, %v; want %s", got, err, org)
	}
	if got, err := repo.accountOrganization(ctx, loner); err != nil || got != defaultOrg {
		t.Fatalf("account without a membership: %s, %v; want the default organization %s", got, err, defaultOrg)
	}
}
