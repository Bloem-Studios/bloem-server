package tenancy_test

// The tenant organization model against a live database: creation is
// idempotent on the park claim, limits changes freeze/thaw per the product
// ruling (a quota freeze lifts itself, an admin freeze never does), the
// slot gate refuses a full or frozen tenant, and the playback limits lookup
// sees freezes and limit updates immediately via a direct indexed lookup
// with no process-local cache.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/migrations"
)

// testTenantPool returns a pool whose membership policy authority has been
// handed over, which is the steady state almost every test wants.
func testTenantPool(t *testing.T) (context.Context, *pgxpool.Pool, *tenancy.Store) {
	t.Helper()
	ctx, pool, store := buildTenantPool(t)
	return ctx, pool, store
}

// buildTenantPool leaves the authority in the compatibility phase,
// for the tests that assert what the freeze itself does.
//
// It builds its own database rather than sharing one. Finalization is per
// database and one-way, so a freeze test cannot share with the tests that hand
// the authority over: whichever ran first would decide what the other sees.
func buildTenantPool(t *testing.T) (context.Context, *pgxpool.Pool, *tenancy.Store) {
	return buildTenantPoolWithMigrations(t, migrations.FS)
}

func buildTenantPoolWithMigrations(t *testing.T, migrationFS fs.FS) (context.Context, *pgxpool.Pool, *tenancy.Store) {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect maintenance database: %v", err)
	}
	name := fmt.Sprintf("bloem_tenancy_freeze_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close()
		t.Fatalf("create disposable database: %v", err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatalf("parse test database URL: %v", err)
	}
	config.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		admin.Close()
		t.Fatalf("connect disposable database: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
		admin.Close()
	})
	if err := database.RunMigrations(ctx, pool, migrationFS, "sql"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return ctx, pool, tenancy.NewStore(pool)
}

func seedTenantAccount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) int {
	t.Helper()
	var id int
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (email, username, password_hash, role)
		VALUES ($1, $2, 'x', 'user') RETURNING id`,
		name+"@tenant.test", name).Scan(&id); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id)
	})
	return id
}

func uniqueServiceID(t *testing.T, label string) string {
	t.Helper()
	return fmt.Sprintf("%s-%s-%d", label, t.Name(), time.Now().UnixNano())
}

func TestTenantOrganizationLifecycle(t *testing.T) {
	ctx, pool, store := testTenantPool(t)
	serviceID := uniqueServiceID(t, "svc")

	created, err := store.CreateTenantOrganization(ctx, tenancy.CreateTenantOrganizationInput{
		Name: "Acme Streams", ExternalOperatorID: "op-1", ExternalServiceID: serviceID,
		Slots: 2, Transcodes: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Frozen {
		t.Fatalf("a fresh tenant organization must not be frozen: %+v", created)
	}
	var defaultAccessGroups int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM access_groups
		WHERE organization_id = $1 AND is_default`, created.ID).Scan(&defaultAccessGroups); err != nil {
		t.Fatalf("count fresh tenant default access groups: %v", err)
	}
	if defaultAccessGroups != 1 {
		t.Fatalf("fresh tenant default access groups = %d, want 1", defaultAccessGroups)
	}

	// Idempotent on the park claim: a replayed fulfill job adopts, never mints.
	again, err := store.CreateTenantOrganization(ctx, tenancy.CreateTenantOrganizationInput{
		Name: "Acme Streams (replay)", ExternalOperatorID: "op-1", ExternalServiceID: serviceID,
		Slots: 99, Transcodes: 99,
	})
	if err != nil || again.ID != created.ID || again.Slots != 2 {
		t.Fatalf("replayed create = (%+v, %v), want the original tenant unchanged", again, err)
	}

	// Slot gate: room for two admin members (an admin membership activates
	// the tenant), then full.
	if err := store.TenantSlotFree(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	memberOne := seedTenantAccount(t, ctx, pool, "member-one")
	if _, err := store.ProvisionTenantMembership(ctx, created.ID, memberOne, "admin"); err != nil {
		t.Fatalf("provision first member: %v", err)
	}
	memberTwo := seedTenantAccount(t, ctx, pool, "member-two")
	if _, err := store.ProvisionTenantMembership(ctx, created.ID, memberTwo, "user"); err != nil {
		t.Fatalf("provision second member: %v", err)
	}
	if err := store.TenantSlotFree(ctx, created.ID); !errors.Is(err, tenancy.ErrTenantSlotsExhausted) {
		t.Fatalf("full tenant slot gate = %v", err)
	}
	listed, err := store.ListTenantOrganizations(ctx)
	found := false
	for _, item := range listed {
		if item.ID == created.ID {
			found = true
			if item.SlotsUsed != 2 {
				t.Fatalf("listed slots_used = %d, want 2", item.SlotsUsed)
			}
		}
	}
	if err != nil || !found {
		t.Fatalf("list = (%+v, %v), want to find %s", listed, err, created.ID)
	}

	// Downgrade below usage: frozen IMMEDIATELY, reason quota.
	downgraded, err := store.UpdateTenantOrganizationLimits(ctx, created.ID, 1, 1)
	if err != nil || !downgraded.Frozen || downgraded.FrozenReason != tenancy.TenantFrozenReasonQuota {
		t.Fatalf("downgrade = (%+v, %v), want an immediate quota freeze", downgraded, err)
	}
	// A thaw while still over quota re-freezes: the ruling holds.
	thawed, err := store.SetTenantOrganizationFrozen(ctx, created.ID, false)
	if err != nil || !thawed.Frozen || thawed.FrozenReason != tenancy.TenantFrozenReasonQuota {
		t.Fatalf("thaw over quota = (%+v, %v), want still frozen", thawed, err)
	}
	// Upgrading back over usage lifts the QUOTA freeze automatically.
	upgraded, err := store.UpdateTenantOrganizationLimits(ctx, created.ID, 4, 2)
	if err != nil || upgraded.Frozen {
		t.Fatalf("upgrade = (%+v, %v), want thawed", upgraded, err)
	}
	// An ADMIN freeze survives a limits change; only thaw lifts it.
	if _, err := store.SetTenantOrganizationFrozen(ctx, created.ID, true); err != nil {
		t.Fatal(err)
	}
	afterLimits, err := store.UpdateTenantOrganizationLimits(ctx, created.ID, 5, 2)
	if err != nil || !afterLimits.Frozen || afterLimits.FrozenReason != tenancy.TenantFrozenReasonAdmin {
		t.Fatalf("admin freeze after limits = (%+v, %v), want frozen", afterLimits, err)
	}
	unfrozen, err := store.SetTenantOrganizationFrozen(ctx, created.ID, false)
	if err != nil || unfrozen.Frozen {
		t.Fatalf("admin thaw = (%+v, %v)", unfrozen, err)
	}

	// Teardown, in the order the wire contract requires the admin handler to
	// follow: the organization retires FIRST (this also clears the owner
	// reference — memberOne is the tenant's owner by now, and that FK is
	// RESTRICT, not CASCADE), THEN member accounts are deleted through the
	// caller's own user repository in production; a raw delete here stands
	// in for it.
	if err := store.DeleteTenantOrganization(ctx, created.ID); err != nil {
		t.Fatalf("delete = %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, []int{memberOne, memberTwo}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTenantOrganization(ctx, created.ID); !errors.Is(err, tenancy.ErrTenantOrganizationNotFound) {
		t.Fatalf("second delete = %v, want ErrTenantOrganizationNotFound", err)
	}
	if _, err := store.GetTenantOrganization(ctx, created.ID); !errors.Is(err, tenancy.ErrTenantOrganizationNotFound) {
		t.Fatalf("get after delete = %v, want ErrTenantOrganizationNotFound", err)
	}

	// A canceled-then-re-sold park service — the identical name AND the
	// identical external_service_id — must become a brand new tenant, not
	// collide with the retired row it replaces. Name and service id derive
	// the same slug deterministically, so this also pins that retiring a
	// tenant frees its slug, not just its external_service_id.
	recreated, err := store.CreateTenantOrganization(ctx, tenancy.CreateTenantOrganizationInput{
		Name: "Acme Streams", ExternalOperatorID: "op-1", ExternalServiceID: serviceID,
		Slots: 3, Transcodes: 1,
	})
	if err != nil {
		t.Fatalf("recreate after delete = %v, want a fresh tenant, not a collision", err)
	}
	if recreated.ID == created.ID {
		t.Fatalf("recreate after delete reused the retired organization's id")
	}
	t.Cleanup(func() { _ = store.DeleteTenantOrganization(context.Background(), recreated.ID) })
}

func TestTenantOrganizationCallerOwnedTransactionsRollback(t *testing.T) {
	ctx, pool, store := testTenantPool(t)

	createServiceID := uniqueServiceID(t, "rollback-create")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateTenantOrganizationInTransaction(ctx, tx, tenancy.CreateTenantOrganizationInput{
		Name: "Rolled back create", ExternalServiceID: createServiceID, Slots: 1, Transcodes: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var created bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE external_service_id=$1)`, createServiceID).Scan(&created); err != nil || created {
		t.Fatalf("create survived rollback=%v, err=%v", created, err)
	}

	tenant, err := store.CreateTenantOrganization(ctx, tenancy.CreateTenantOrganizationInput{
		Name: "Rollback mutations", ExternalServiceID: uniqueServiceID(t, "rollback-mutate"), Slots: 1, Transcodes: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.DeleteTenantOrganization(context.Background(), tenant.ID) })

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetTenantOrganizationFrozenInTransaction(ctx, tx, tenant.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err := store.GetTenantOrganization(ctx, tenant.ID); err != nil || current.Frozen {
		t.Fatalf("freeze survived rollback: %+v, err=%v", current, err)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateTenantOrganizationLimitsInTransaction(ctx, tx, tenant.ID, 3, 2); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err := store.GetTenantOrganization(ctx, tenant.ID); err != nil || current.Slots != 1 || current.Transcodes != 0 {
		t.Fatalf("limits survived rollback: %+v, err=%v", current, err)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTenantOrganizationInTransaction(ctx, tx, tenant.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetTenantOrganization(ctx, tenant.ID); err != nil {
		t.Fatalf("delete survived rollback: %v", err)
	}
}

func TestTenantLimitsForUserSeesFreezesImmediately(t *testing.T) {
	ctx, pool, store := testTenantPool(t)
	serviceID := uniqueServiceID(t, "svc")

	created, err := store.CreateTenantOrganization(ctx, tenancy.CreateTenantOrganizationInput{
		Name: "Freezer", ExternalOperatorID: "op-1", ExternalServiceID: serviceID,
		Slots: 3, Transcodes: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	accountID := seedTenantAccount(t, ctx, pool, "member-frozen")
	// t.Cleanup is LIFO: registered after seedTenantAccount's own cleanup,
	// so this runs FIRST — clearing the organization's owner reference
	// before that cleanup tries to delete the account. An account still
	// named as an organization's owner cannot be deleted (RESTRICT), and
	// this one becomes exactly that the moment it holds an admin
	// membership, below.
	t.Cleanup(func() { _ = store.DeleteTenantOrganization(context.Background(), created.ID) })
	if _, err := store.ProvisionTenantMembership(ctx, created.ID, accountID, "admin"); err != nil {
		t.Fatal(err)
	}

	limits, err := store.TenantLimitsForUser(ctx, accountID)
	if err != nil || limits.TenantID == "" || limits.MaxTranscodes != 4 || limits.Frozen {
		t.Fatalf("limits = (%+v, %v)", limits, err)
	}
	// The lookup queries PostgreSQL directly with no process-local cache, so a
	// freeze reaches playback admission immediately.
	if _, err := store.SetTenantOrganizationFrozen(ctx, created.ID, true); err != nil {
		t.Fatal(err)
	}
	limits, err = store.TenantLimitsForUser(ctx, accountID)
	if err != nil || !limits.Frozen {
		t.Fatalf("limits after freeze = (%+v, %v), want frozen NOW", limits, err)
	}

	// Unfreeze and update transcode limit through UpdateTenantOrganizationLimits.
	if _, err := store.SetTenantOrganizationFrozen(ctx, created.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateTenantOrganizationLimits(ctx, created.ID, 3, 9); err != nil {
		t.Fatal(err)
	}
	limits, err = store.TenantLimitsForUser(ctx, accountID)
	if err != nil || limits.Frozen || limits.MaxTranscodes != 9 {
		t.Fatalf("limits after update = (%+v, %v), want max_transcodes=9 unfrozen", limits, err)
	}

	// Simulate an out-of-band update (another replica or admin store updating
	// the organization row directly without any process-local invalidation).
	if _, err := pool.Exec(ctx, `UPDATE organizations SET transcodes = 2, status = 'suspended' WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	limits, err = store.TenantLimitsForUser(ctx, accountID)
	if err != nil || !limits.Frozen || limits.MaxTranscodes != 2 {
		t.Fatalf("limits after out-of-band update = (%+v, %v), want max_transcodes=2 frozen NOW", limits, err)
	}

	// An account with no tenant organization membership answers the zero value.
	plainID := seedTenantAccount(t, ctx, pool, "plain-user")
	limits, err = store.TenantLimitsForUser(ctx, plainID)
	if err != nil || limits.TenantID != "" {
		t.Fatalf("untenanted limits = (%+v, %v)", limits, err)
	}
}

type fakeLimitRow struct {
	id         uuid.UUID
	transcodes int
	status     tenancy.OrganizationStatus
}

type fakeLimitRows struct {
	pgx.Rows
	items []fakeLimitRow
	index int
}

func (r *fakeLimitRows) Next() bool {
	if r.index >= len(r.items) {
		return false
	}
	r.index++
	return true
}

func (r *fakeLimitRows) Scan(dest ...any) error {
	row := r.items[r.index-1]
	*(dest[0].(*uuid.UUID)) = row.id
	*(dest[1].(*int)) = row.transcodes
	*(dest[2].(*tenancy.OrganizationStatus)) = row.status
	return nil
}

func (r *fakeLimitRows) Err() error { return nil }
func (r *fakeLimitRows) Close()     {}

type fakeLimitTx struct {
	pgx.Tx
	queries int
	rows    []fakeLimitRow
}

func (tx *fakeLimitTx) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	tx.queries++
	copied := append([]fakeLimitRow(nil), tx.rows...)
	return &fakeLimitRows{items: copied}, nil
}

func TestTenantLimitsForUserReadsLiveUpdatesWithoutCache(t *testing.T) {
	ctx := context.Background()
	store := tenancy.NewStore(nil)
	orgID := uuid.New()
	tx := &fakeLimitTx{
		rows: []fakeLimitRow{{id: orgID, transcodes: 4, status: tenancy.OrganizationActive}},
	}

	limits, err := store.TenantLimitsForUserInTransaction(ctx, tx, 42)
	if err != nil || limits.TenantID != orgID.String() || limits.MaxTranscodes != 4 || limits.Frozen {
		t.Fatalf("initial limits = (%+v, %v)", limits, err)
	}

	// Update organization limits out of band — the very next lookup must read
	// fresh state rather than serving a cached entry.
	tx.rows = []fakeLimitRow{{id: orgID, transcodes: 12, status: tenancy.OrganizationSuspended}}
	limits, err = store.TenantLimitsForUserInTransaction(ctx, tx, 42)
	if err != nil || limits.TenantID != orgID.String() || limits.MaxTranscodes != 12 || !limits.Frozen {
		t.Fatalf("updated limits = (%+v, %v), want transcodes=12 frozen=true", limits, err)
	}
	if tx.queries != 2 {
		t.Fatalf("query count = %d, want 2 (no stale cache)", tx.queries)
	}

	// Ambiguous multi-tenant membership yields the zero value.
	tx.rows = []fakeLimitRow{
		{id: orgID, transcodes: 12, status: tenancy.OrganizationActive},
		{id: uuid.New(), transcodes: 3, status: tenancy.OrganizationActive},
	}
	limits, err = store.TenantLimitsForUserInTransaction(ctx, tx, 42)
	if err != nil || limits != (tenancy.TenantUserLimits{}) {
		t.Fatalf("ambiguous limits = (%+v, %v), want zero value", limits, err)
	}

	// No tenant membership yields the zero value.
	tx.rows = nil
	limits, err = store.TenantLimitsForUserInTransaction(ctx, tx, 42)
	if err != nil || limits != (tenancy.TenantUserLimits{}) {
		t.Fatalf("empty limits = (%+v, %v), want zero value", limits, err)
	}
}
