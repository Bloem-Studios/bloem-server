package tenancy_test

// Suspensions on a switchable database. Stock Silo reads neither memberships
// nor organizations: only users.enabled and its own sessions. A suspension
// made in Bloem must therefore reach those before Silo serves, or the person
// Bloem suspended signs in to Silo again.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

func accountEnabled(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int) bool {
	t.Helper()
	var enabled bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM users WHERE id = $1`, id).Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	return enabled
}

func TestPlatformMembershipSuspensionReachesSiloWhileSwitching(t *testing.T) {
	ctx, pool, store := buildTenantPool(t)
	user := siloAccount(t, ctx, pool, "u1", "user")
	admin := siloAccount(t, ctx, pool, "admin1", "admin")
	if _, err := tenancy.EnableSiloSwitching(ctx, pool); err != nil {
		t.Fatal(err)
	}
	session := openSession(t, ctx, pool, user)
	var organizationID, membershipID uuid.UUID
	var revision int64
	if err := pool.QueryRow(ctx, `
		SELECT organization_id, id, security_revision FROM organization_memberships WHERE account_id = $1`, user).
		Scan(&organizationID, &membershipID, &revision); err != nil {
		t.Fatal(err)
	}
	actor := tenancy.WithAdminMutationActor(ctx, tenancy.AdminMutationActor{
		AccountID: admin, PlatformRole: "platform_admin", AuthorityContext: "platform", RequestID: "switching-test",
	})
	suspended := tenancy.MembershipSuspended
	membership, _, err := store.UpdateMembership(actor, organizationID, membershipID, revision, tenancy.UpdateMembershipInput{Status: &suspended})
	if err != nil {
		t.Fatalf("suspend membership: %v", err)
	}
	if accountEnabled(t, ctx, pool, user) {
		t.Fatal("a suspended member's account stays enabled, so stock Silo lets them sign in")
	}
	if !sessionRevoked(t, ctx, pool, session) {
		t.Fatal("a suspended member's Silo session survived")
	}

	active := tenancy.MembershipActive
	if _, _, err := store.UpdateMembership(actor, organizationID, membershipID, membership.SecurityRevision, tenancy.UpdateMembershipInput{Status: &active}); err != nil {
		t.Fatalf("resume membership: %v", err)
	}
	if !accountEnabled(t, ctx, pool, user) {
		t.Fatal("resuming the membership left the account switched off")
	}
}

func TestMembershipSuspensionStaysInBloemWithoutSwitching(t *testing.T) {
	ctx, pool, _ := buildTenantPool(t)
	user := siloAccount(t, ctx, pool, "u1", "user")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tenancy.CarryMembershipSuspensionInTransaction(ctx, tx, user, true); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !accountEnabled(t, ctx, pool, user) {
		t.Fatal("without switching the tenant resolver enforces a suspension; the account must stay as it was")
	}
}

func TestEnableSiloSwitchingCarriesEarlierSuspensions(t *testing.T) {
	ctx, pool, _ := buildTenantPool(t)
	user := siloAccount(t, ctx, pool, "u1", "user")
	if _, err := pool.Exec(ctx, `UPDATE organization_memberships SET status = 'suspended' WHERE account_id = $1`, user); err != nil {
		t.Fatal(err)
	}
	session := openSession(t, ctx, pool, user)
	if _, err := tenancy.EnableSiloSwitching(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if accountEnabled(t, ctx, pool, user) || !sessionRevoked(t, ctx, pool, session) {
		t.Fatal("enabling switching left a member suspended before it enabled for stock Silo")
	}
}

func TestPrepareForSiloRefusesSuspensionsSiloWouldIgnore(t *testing.T) {
	ctx, pool, user, _ := switchablePool(t)

	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM organizations`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE organizations SET status = 'suspended'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.PrepareForSilo(ctx, pool); err == nil || !strings.Contains(err.Error(), "suspended or retired") {
		t.Fatalf("prepare with a suspended organization: %v, want a refusal", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE organizations SET status = $1`, status); err != nil {
		t.Fatal(err)
	}

	// A suspension written past the carrying paths.
	if _, err := pool.Exec(ctx, `UPDATE organization_memberships SET status = 'suspended' WHERE account_id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.PrepareForSilo(ctx, pool); err == nil || !strings.Contains(err.Error(), "suspended member") {
		t.Fatalf("prepare with a suspended member still enabled: %v, want a refusal", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET enabled = false WHERE id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.PrepareForSilo(ctx, pool); err != nil {
		t.Fatalf("prepare once the suspension reached the account: %v", err)
	}
}
