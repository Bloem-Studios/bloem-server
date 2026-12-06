package adultbridge

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type stubRow struct {
	scanFn func(dest ...any) error
}

func (r stubRow) Scan(dest ...any) error { return r.scanFn(dest...) }

type stubQueryer struct {
	fn func(ctx context.Context, sql string, args ...any) pgx.Row
}

func (q stubQueryer) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return q.fn(ctx, sql, args...)
}

func TestPGStoreValidationAndNilPoolFailClosed(t *testing.T) {
	ctx := context.Background()
	store := NewPGStore(nil)
	orgID := uuid.New()

	if _, err := store.GetOrganizationEntitlement(ctx, uuid.Nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("GetOrganizationEntitlement(nil) err = %v, want ErrInvalidInput", err)
	}
	if _, err := store.GetOrganizationEntitlement(ctx, orgID); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("GetOrganizationEntitlement(nil pool) err = %v, want ErrStoreUnavailable", err)
	}
	if _, err := store.SetOrganizationEntitlement(ctx, uuid.Nil, true, 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SetOrganizationEntitlement(nil) err = %v, want ErrInvalidInput", err)
	}
	if _, err := store.SetOrganizationEntitlement(ctx, orgID, true, 1); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("SetOrganizationEntitlement(nil pool) err = %v, want ErrStoreUnavailable", err)
	}
	if _, err := store.GetProfileAccess(ctx, 0, "p1"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("GetProfileAccess(user 0) err = %v, want ErrInvalidInput", err)
	}
	if _, err := store.GetProfileAccess(ctx, 1, "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("GetProfileAccess(empty profile) err = %v, want ErrInvalidInput", err)
	}
	if _, err := store.GetProfileAccess(ctx, 1, "p1"); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("GetProfileAccess(nil pool) err = %v, want ErrStoreUnavailable", err)
	}
	if _, err := store.UpsertProfileAccess(ctx, 1, "p1", true, true); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("UpsertProfileAccess(nil pool) err = %v, want ErrStoreUnavailable", err)
	}
	if _, err := store.BumpProfileUnlockedRev(ctx, 1, "p1"); !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("BumpProfileUnlockedRev(nil pool) err = %v, want ErrStoreUnavailable", err)
	}
}

func TestPGStoreMissingRowsDefaultDenyAndFKMapping(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()

	noRowsStore := &PGStore{db: stubQueryer{fn: func(context.Context, string, ...any) pgx.Row {
		return stubRow{scanFn: func(...any) error { return pgx.ErrNoRows }}
	}}}

	ent, err := noRowsStore.GetOrganizationEntitlement(ctx, orgID)
	if err != nil {
		t.Fatalf("GetOrganizationEntitlement missing row err = %v", err)
	}
	if ent.Enabled || ent.OrganizationID != orgID {
		t.Fatalf("GetOrganizationEntitlement missing row = %+v, want Enabled=false", ent)
	}

	acc, err := noRowsStore.GetProfileAccess(ctx, 7, "prof-1")
	if err != nil {
		t.Fatalf("GetProfileAccess missing row err = %v", err)
	}
	if acc.OptedIn || acc.AgeConfirmed() || acc.UserID != 7 || acc.ProfileID != "prof-1" {
		t.Fatalf("GetProfileAccess missing row = %+v, want OptedIn=false AgeConfirmed=false", acc)
	}

	fkOrgStore := &PGStore{db: stubQueryer{fn: func(context.Context, string, ...any) pgx.Row {
		return stubRow{scanFn: func(...any) error {
			return &pgconn.PgError{
				Code:           pgForeignKeyViolationCode,
				ConstraintName: "bloem_organization_adult_entitlements_organization_id_fkey",
			}
		}}
	}}}
	if _, err := fkOrgStore.SetOrganizationEntitlement(ctx, orgID, true, 1); !errors.Is(err, ErrOrganizationNotFound) {
		t.Fatalf("SetOrganizationEntitlement FK err = %v, want ErrOrganizationNotFound", err)
	}

	fkProfileStore := &PGStore{db: stubQueryer{fn: func(context.Context, string, ...any) pgx.Row {
		return stubRow{scanFn: func(...any) error {
			return &pgconn.PgError{
				Code:           pgForeignKeyViolationCode,
				ConstraintName: "bloem_profile_adult_access_user_id_profile_id_fkey",
			}
		}}
	}}}
	if _, err := fkProfileStore.UpsertProfileAccess(ctx, 7, "missing", true, true); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("UpsertProfileAccess FK err = %v, want ErrProfileNotFound", err)
	}
	if _, err := fkProfileStore.BumpProfileUnlockedRev(ctx, 7, "missing"); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("BumpProfileUnlockedRev FK err = %v, want ErrProfileNotFound", err)
	}
}

func TestPGStoreRoundTripWithStubRows(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	actor := 42

	store := &PGStore{db: stubQueryer{fn: func(_ context.Context, _ string, args ...any) pgx.Row {
		return stubRow{scanFn: func(dest ...any) error {
			switch len(dest) {
			case 4:
				*dest[0].(*uuid.UUID) = orgID
				*dest[1].(*bool) = args[1].(bool)
				*dest[2].(**int) = &actor
				*dest[3].(*time.Time) = now
			case 6:
				*dest[0].(*int) = args[0].(int)
				*dest[1].(*string) = args[1].(string)
				*dest[2].(*bool) = args[2].(bool)
				*dest[3].(**time.Time) = &now
				*dest[4].(*int64) = 3
				*dest[5].(*time.Time) = now
			case 1:
				*dest[0].(*int64) = 4
			}
			return nil
		}}
	}}}

	ent, err := store.SetOrganizationEntitlement(ctx, orgID, true, actor)
	if err != nil || !ent.Enabled || ent.UpdatedByUserID == nil || *ent.UpdatedByUserID != actor {
		t.Fatalf("SetOrganizationEntitlement = %+v, err=%v", ent, err)
	}
	acc, err := store.UpsertProfileAccess(ctx, 7, "prof-1", true, true)
	if err != nil || !acc.OptedIn || !acc.AgeConfirmed() || acc.UnlockedRev != 3 {
		t.Fatalf("UpsertProfileAccess = %+v, err=%v", acc, err)
	}
	rev, err := store.BumpProfileUnlockedRev(ctx, 7, "prof-1")
	if err != nil || rev != 4 {
		t.Fatalf("BumpProfileUnlockedRev = %d, err=%v, want 4", rev, err)
	}
}

func testDBPool(t *testing.T) *pgxpool.Pool {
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

func seedAdultStoreFixture(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, int, string) {
	t.Helper()
	ctx := context.Background()
	suffix := uuid.NewString()[:8]
	name := "adult-bridge-" + suffix

	var userID int
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (username, email, password_hash, role, enabled)
		VALUES ($1, $2, 'x', 'admin', true) RETURNING id`, name, name+"@example.test").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO organizations (slug, name, status, owner_account_id)
		VALUES ($1, $1, 'active', $2) RETURNING id`, name, userID).Scan(&orgID); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO organization_memberships (organization_id, account_id, status, legacy_role)
		VALUES ($1, $2, 'active', 'user')`, orgID, userID); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	var groupID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO access_groups (organization_id, name) VALUES ($1, $2) RETURNING id`, orgID, name+"-group").Scan(&groupID); err != nil {
		t.Fatalf("seed access_group: %v", err)
	}
	profileID := "prof-" + suffix
	if _, err := pool.Exec(ctx, `
		INSERT INTO user_profiles (id, user_id, name, organization_id, access_group_id)
		VALUES ($1, $2, 'Primary', $3, $4)`, profileID, userID, orgID, groupID); err != nil {
		t.Fatalf("seed profile: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM user_profiles WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM organization_memberships WHERE organization_id = $1 AND account_id = $2`, orgID, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})
	return orgID, userID, profileID
}

func TestPGStoreDB(t *testing.T) {
	pool := testDBPool(t)
	ctx := context.Background()
	store := NewPGStore(pool)
	orgID, userID, profileID := seedAdultStoreFixture(t, pool)

	ent, err := store.GetOrganizationEntitlement(ctx, orgID)
	if err != nil || ent.Enabled {
		t.Fatalf("default org entitlement = %+v, err=%v, want disabled", ent, err)
	}
	ent, err = store.SetOrganizationEntitlement(ctx, orgID, true, userID)
	if err != nil || !ent.Enabled || ent.UpdatedByUserID == nil || *ent.UpdatedByUserID != userID {
		t.Fatalf("enable org entitlement = %+v, err=%v", ent, err)
	}
	if _, err := store.SetOrganizationEntitlement(ctx, uuid.New(), true, userID); !errors.Is(err, ErrOrganizationNotFound) {
		t.Fatalf("unknown org err = %v, want ErrOrganizationNotFound", err)
	}

	acc, err := store.GetProfileAccess(ctx, userID, profileID)
	if err != nil || acc.OptedIn || acc.AgeConfirmed() {
		t.Fatalf("default profile access = %+v, err=%v, want opted_in=false", acc, err)
	}
	acc, err = store.UpsertProfileAccess(ctx, userID, profileID, true, true)
	if err != nil || !acc.OptedIn || !acc.AgeConfirmed() || acc.UnlockedRev != 1 {
		t.Fatalf("opt-in profile access = %+v, err=%v", acc, err)
	}
	accOut, err := store.UpsertProfileAccess(ctx, userID, profileID, false, false)
	if err != nil || accOut.OptedIn || !accOut.AgeConfirmed() || accOut.UnlockedRev != 2 {
		t.Fatalf("opt-out profile access = %+v, err=%v, want rev=2", accOut, err)
	}
	rev, err := store.BumpProfileUnlockedRev(ctx, userID, profileID)
	if err != nil || rev != 3 {
		t.Fatalf("bump rev = %d, err=%v, want 3", rev, err)
	}
	if _, err := store.BumpProfileUnlockedRev(ctx, userID, "nonexistent"); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("unknown profile bump err = %v, want ErrProfileNotFound", err)
	}
}
