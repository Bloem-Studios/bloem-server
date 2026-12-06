package resourcetenancy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type stubResRow struct {
	scan func(...any) error
}

func (r stubResRow) Scan(dest ...any) error { return r.scan(dest...) }

type stubPlatformLibListRow struct {
	folderID int64
	name     string
	kind     string
	ent      *LibraryEntitlement
}

type stubPlatformLibRows struct {
	pgx.Rows
	items []stubPlatformLibListRow
	idx   int
}

func (r *stubPlatformLibRows) Next() bool {
	if r.idx >= len(r.items) {
		return false
	}
	r.idx++
	return true
}

func (r *stubPlatformLibRows) Scan(dest ...any) error {
	item := r.items[r.idx-1]
	*(dest[0].(*int64)) = item.folderID
	*(dest[1].(*string)) = item.name
	*(dest[2].(*string)) = item.kind
	if item.ent != nil {
		id := item.ent.ID
		orgID := item.ent.OrganizationID
		status := item.ent.Status
		rev := item.ent.SecurityRevision
		*(dest[3].(**uuid.UUID)) = &id
		*(dest[4].(**uuid.UUID)) = &orgID
		*(dest[5].(**EntitlementStatus)) = &status
		*(dest[6].(**int64)) = &rev
	} else {
		*(dest[3].(**uuid.UUID)) = nil
		*(dest[4].(**uuid.UUID)) = nil
		*(dest[5].(**EntitlementStatus)) = nil
		*(dest[6].(**int64)) = nil
	}
	return nil
}

func (r *stubPlatformLibRows) Err() error { return nil }
func (r *stubPlatformLibRows) Close()     {}

type stubPlatformLibTx struct {
	pgx.Tx
	orgExists          bool
	policyRevision     int64
	folderExists       bool
	folderName         string
	folderType         string
	folderOwnerID      uuid.UUID
	folderOwnerKind    OwnerKind
	existingEnt        *LibraryEntitlement
	insertedEntID      uuid.UUID
	listRows           []stubPlatformLibListRow
	revokeRowsAffected int64
	groupsPruned       int64
	usersPruned        int64
	invitationsPruned  int64
	execSQLs           []string
	bumpedRevision     bool
}

func (t *stubPlatformLibTx) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return &stubPlatformLibRows{items: t.listRows}, nil
}

func (t *stubPlatformLibTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	switch {
	case strings.Contains(sql, "SELECT EXISTS (SELECT 1 FROM organizations"):
		return stubResRow{scan: func(dest ...any) error {
			*(dest[0].(*bool)) = t.orgExists
			return nil
		}}
	case strings.Contains(sql, "SELECT policy_revision") && strings.Contains(sql, "FROM organizations"):
		return stubResRow{scan: func(dest ...any) error {
			if !t.orgExists {
				return pgx.ErrNoRows
			}
			*(dest[0].(*int64)) = t.policyRevision
			return nil
		}}
	case strings.Contains(sql, "SELECT f.name, f.type, ro.id, ro.kind"):
		return stubResRow{scan: func(dest ...any) error {
			if !t.folderExists {
				return pgx.ErrNoRows
			}
			*(dest[0].(*string)) = t.folderName
			*(dest[1].(*string)) = t.folderType
			*(dest[2].(*uuid.UUID)) = t.folderOwnerID
			*(dest[3].(*OwnerKind)) = t.folderOwnerKind
			return nil
		}}
	case strings.Contains(sql, "SELECT ro.kind") && strings.Contains(sql, "FROM media_folders"):
		return stubResRow{scan: func(dest ...any) error {
			if !t.folderExists {
				return pgx.ErrNoRows
			}
			*(dest[0].(*OwnerKind)) = t.folderOwnerKind
			return nil
		}}
	case strings.Contains(sql, "FROM organization_entitlements") && strings.Contains(sql, "FOR UPDATE"):
		return stubResRow{scan: func(dest ...any) error {
			if t.existingEnt == nil {
				return pgx.ErrNoRows
			}
			*(dest[0].(*uuid.UUID)) = t.existingEnt.ID
			*(dest[1].(*uuid.UUID)) = t.existingEnt.OrganizationID
			*(dest[2].(*EntitlementStatus)) = t.existingEnt.Status
			*(dest[3].(*int64)) = t.existingEnt.SecurityRevision
			return nil
		}}
	case strings.Contains(sql, "UPDATE organization_entitlements") && strings.Contains(sql, "SET status = 'active'"):
		return stubResRow{scan: func(dest ...any) error {
			*(dest[0].(*uuid.UUID)) = t.existingEnt.ID
			*(dest[1].(*uuid.UUID)) = t.existingEnt.OrganizationID
			*(dest[2].(*EntitlementStatus)) = EntitlementActive
			*(dest[3].(*int64)) = t.existingEnt.SecurityRevision + 1
			return nil
		}}
	case strings.Contains(sql, "INSERT INTO organization_entitlements"):
		return stubResRow{scan: func(dest ...any) error {
			*(dest[0].(*uuid.UUID)) = t.insertedEntID
			*(dest[1].(*uuid.UUID)) = t.folderOwnerID
			*(dest[2].(*EntitlementStatus)) = EntitlementActive
			*(dest[3].(*int64)) = 1
			return nil
		}}
	case strings.Contains(sql, "UPDATE organizations") && strings.Contains(sql, "policy_revision = policy_revision + 1"):
		t.bumpedRevision = true
		t.policyRevision++
		return stubResRow{scan: func(dest ...any) error {
			*(dest[0].(*int64)) = t.policyRevision
			return nil
		}}
	default:
		return stubResRow{scan: func(...any) error { return pgx.ErrNoRows }}
	}
}

func (t *stubPlatformLibTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	t.execSQLs = append(t.execSQLs, sql)
	switch {
	case strings.Contains(sql, "UPDATE organization_entitlements") && strings.Contains(sql, "status = 'revoked'"):
		return pgconn.NewCommandTag(cmdTag("UPDATE", t.revokeRowsAffected)), nil
	case strings.Contains(sql, "UPDATE access_groups"):
		return pgconn.NewCommandTag(cmdTag("UPDATE", t.groupsPruned)), nil
	case strings.Contains(sql, "UPDATE users"):
		return pgconn.NewCommandTag(cmdTag("UPDATE", t.usersPruned)), nil
	case strings.Contains(sql, "UPDATE invitations"):
		return pgconn.NewCommandTag(cmdTag("UPDATE", t.invitationsPruned)), nil
	case strings.Contains(sql, "DELETE FROM user_profile_allowed_libraries"):
		return pgconn.NewCommandTag("DELETE 1"), nil
	case strings.Contains(sql, "INSERT INTO bloem_organization_libraries"):
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "DELETE FROM bloem_organization_libraries"):
		return pgconn.NewCommandTag("DELETE 1"), nil
	default:
		return pgconn.NewCommandTag("UPDATE 0"), nil
	}
}

func hasExecSQL(sqls []string, substr string) bool {
	for _, s := range sqls {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

func cmdTag(verb string, n int64) string {
	switch n {
	case 0:
		return verb + " 0"
	case 1:
		return verb + " 1"
	case 2:
		return verb + " 2"
	default:
		return verb + " 3"
	}
}

func TestPlatformLibraryListAndValidationUnit(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()
	entID := uuid.New()

	// Missing org -> ErrOrganizationNotFound
	txMissing := &stubPlatformLibTx{orgExists: false}
	if _, err := listPlatformLibrariesForOrganization(ctx, txMissing, orgID); !errors.Is(err, tenancy.ErrOrganizationNotFound) {
		t.Fatalf("missing org err = %v, want ErrOrganizationNotFound", err)
	}

	// Active, suspended, and ungranted platform libraries
	tx := &stubPlatformLibTx{
		orgExists: true,
		listRows: []stubPlatformLibListRow{
			{folderID: 10, name: "Movies", kind: "movies", ent: &LibraryEntitlement{ID: entID, OrganizationID: orgID, Status: EntitlementActive, SecurityRevision: 2}},
			{folderID: 11, name: "Shows", kind: "shows", ent: &LibraryEntitlement{ID: uuid.New(), OrganizationID: orgID, Status: EntitlementSuspended, SecurityRevision: 1}},
			{folderID: 12, name: "Books", kind: "books", ent: nil},
		},
	}
	items, err := listPlatformLibrariesForOrganization(ctx, tx, orgID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 3 || !items[0].Granted || items[1].Granted || items[2].Granted {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Entitlement == nil || items[1].Entitlement == nil || items[1].Entitlement.Status != EntitlementSuspended || items[2].Entitlement != nil {
		t.Fatalf("entitlements = %+v", items)
	}
}

func newStubPlatformFolderTx(policyRevision int64, ownerKind OwnerKind, existing *LibraryEntitlement) *stubPlatformLibTx {
	return &stubPlatformLibTx{
		orgExists: true, policyRevision: policyRevision, folderExists: true,
		folderName: "Platform Movies", folderType: "movies",
		folderOwnerID: uuid.New(), folderOwnerKind: ownerKind, existingEnt: existing,
	}
}

func TestGrantPlatformLibraryInTxUnit(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()
	actorID := 42

	t.Run("rejects private organization library", func(t *testing.T) {
		tx := newStubPlatformFolderTx(3, OwnerOrganization, nil)
		if _, err := grantPlatformLibraryInTx(ctx, tx, orgID, 5, &actorID, nil); !errors.Is(err, ErrNotPlatformLibrary) {
			t.Fatalf("err = %v, want ErrNotPlatformLibrary", err)
		}
		if tx.bumpedRevision {
			t.Fatal("policy revision must not bump on rejected grant")
		}
	})

	t.Run("rejects nonexistent folder", func(t *testing.T) {
		tx := &stubPlatformLibTx{orgExists: true, policyRevision: 3, folderExists: false}
		if _, err := grantPlatformLibraryInTx(ctx, tx, orgID, 999, &actorID, nil); !errors.Is(err, ErrResourceHidden) {
			t.Fatalf("err = %v, want ErrResourceHidden", err)
		}
	})

	t.Run("fresh grant inserts entitlement and bumps policy revision", func(t *testing.T) {
		entID := uuid.New()
		tx := newStubPlatformFolderTx(3, OwnerPlatform, nil)
		tx.insertedEntID = entID
		got, err := grantPlatformLibraryInTx(ctx, tx, orgID, 7, &actorID, nil)
		if err != nil {
			t.Fatalf("grant: %v", err)
		}
		if !got.Library.Granted || got.Library.Entitlement == nil || got.Library.Entitlement.ID != entID || got.PolicyRevision != 4 {
			t.Fatalf("got = %+v", got)
		}
		if !hasExecSQL(tx.execSQLs, "INSERT INTO bloem_organization_libraries") || !hasExecSQL(tx.execSQLs, "DO UPDATE") {
			t.Fatalf("expected bloem_organization_libraries upsert, got execSQLs=%v", tx.execSQLs)
		}
	})

	t.Run("active grant is idempotent without bumping revision", func(t *testing.T) {
		existing := &LibraryEntitlement{ID: uuid.New(), OrganizationID: orgID, Status: EntitlementActive, SecurityRevision: 2}
		tx := newStubPlatformFolderTx(4, OwnerPlatform, existing)
		got, err := grantPlatformLibraryInTx(ctx, tx, orgID, 7, &actorID, nil)
		if err != nil {
			t.Fatalf("idempotent grant: %v", err)
		}
		if !got.Library.Granted || got.PolicyRevision != 4 || tx.bumpedRevision {
			t.Fatalf("got = %+v bumped=%v, want unchanged policy revision 4", got, tx.bumpedRevision)
		}
		if !hasExecSQL(tx.execSQLs, "INSERT INTO bloem_organization_libraries") || !hasExecSQL(tx.execSQLs, "DO NOTHING") {
			t.Fatalf("expected bloem_organization_libraries DO NOTHING sync on idempotent grant, got execSQLs=%v", tx.execSQLs)
		}
	})

	t.Run("suspended grant is reactivated and bumps revision", func(t *testing.T) {
		existing := &LibraryEntitlement{ID: uuid.New(), OrganizationID: orgID, Status: EntitlementSuspended, SecurityRevision: 2}
		tx := newStubPlatformFolderTx(4, OwnerPlatform, existing)
		got, err := grantPlatformLibraryInTx(ctx, tx, orgID, 7, &actorID, nil)
		if err != nil {
			t.Fatalf("reactivate grant: %v", err)
		}
		if !got.Library.Granted || got.Library.Entitlement.Status != EntitlementActive || got.Library.Entitlement.SecurityRevision != 3 || got.PolicyRevision != 5 {
			t.Fatalf("got = %+v", got)
		}
		if !hasExecSQL(tx.execSQLs, "INSERT INTO bloem_organization_libraries") || !hasExecSQL(tx.execSQLs, "DO UPDATE") {
			t.Fatalf("expected bloem_organization_libraries upsert on reactivate, got execSQLs=%v", tx.execSQLs)
		}
	})
}

func TestRevokePlatformLibraryInTxUnit(t *testing.T) {
	ctx := context.Background()
	orgID := uuid.New()

	t.Run("revokes live entitlement, prunes references, and bumps policy revision", func(t *testing.T) {
		tx := &stubPlatformLibTx{
			orgExists:          true,
			policyRevision:     5,
			folderExists:       true,
			folderOwnerKind:    OwnerPlatform,
			revokeRowsAffected: 1,
			groupsPruned:       2,
			usersPruned:        1,
			invitationsPruned:  1,
		}
		got, err := revokePlatformLibraryInTx(ctx, tx, orgID, 12)
		if err != nil {
			t.Fatalf("revoke: %v", err)
		}
		if !got.Revoked || got.FolderID != 12 || got.AccessGroupsPruned != 2 || got.UsersPruned != 1 || got.InvitationsPruned != 1 || got.PolicyRevision != 6 {
			t.Fatalf("got = %+v", got)
		}
		if !tx.bumpedRevision {
			t.Fatal("expected policy_revision bump on revoke")
		}
		if !hasExecSQL(tx.execSQLs, "DELETE FROM bloem_organization_libraries") {
			t.Fatalf("expected bloem_organization_libraries delete on revoke, got execSQLs=%v", tx.execSQLs)
		}
	})

	t.Run("revoking an ungranted platform library is idempotent", func(t *testing.T) {
		tx := &stubPlatformLibTx{
			orgExists:          true,
			policyRevision:     6,
			folderExists:       true,
			folderOwnerKind:    OwnerPlatform,
			revokeRowsAffected: 0,
		}
		got, err := revokePlatformLibraryInTx(ctx, tx, orgID, 12)
		if err != nil {
			t.Fatalf("idempotent revoke: %v", err)
		}
		if got.Revoked || got.PolicyRevision != 6 || tx.bumpedRevision {
			t.Fatalf("got = %+v bumped=%v", got, tx.bumpedRevision)
		}
	})

	t.Run("rejects revoking a private organization library", func(t *testing.T) {
		tx := &stubPlatformLibTx{
			orgExists:       true,
			policyRevision:  6,
			folderExists:    true,
			folderOwnerKind: OwnerOrganization,
		}
		if _, err := revokePlatformLibraryInTx(ctx, tx, orgID, 12); !errors.Is(err, ErrNotPlatformLibrary) {
			t.Fatalf("err = %v, want ErrNotPlatformLibrary", err)
		}
	})
}

func assertOrgLibraryMirrorRow(t *testing.T, fixture resourceTenancyFixture, orgID uuid.UUID, folderID int64, want bool) {
	t.Helper()
	var present bool
	if err := fixture.pool.QueryRow(fixture.ctx, `SELECT EXISTS (SELECT 1 FROM bloem_organization_libraries WHERE organization_id = $1 AND folder_id = $2)`, orgID, folderID).Scan(&present); err != nil {
		t.Fatalf("check bloem_organization_libraries: %v", err)
	}
	if present != want {
		t.Fatalf("bloem_organization_libraries present=%v, want %v (org=%s folder=%d)", present, want, orgID, folderID)
	}
}

func TestPlatformLibraryGrantAndRevokeLifecycleDB(t *testing.T) {
	fixture := newResourceTenancyFixture(t)
	store := NewStore(fixture.pool)
	orgID := fixture.otherTenant.OrganizationID
	platformFolderID := fixture.platformFolder.ID
	privateFolderID := fixture.organizationFolder.ID

	if _, err := store.GrantPlatformLibrary(fixture.ctx, orgID, privateFolderID, Actor{Service: "platform-test"}); !errors.Is(err, ErrNotPlatformLibrary) {
		t.Fatalf("grant private folder err = %v, want ErrNotPlatformLibrary", err)
	}
	if _, err := store.RevokePlatformLibrary(fixture.ctx, orgID, privateFolderID); !errors.Is(err, ErrNotPlatformLibrary) {
		t.Fatalf("revoke private folder err = %v, want ErrNotPlatformLibrary", err)
	}

	beforeList, err := store.ListPlatformLibrariesForOrganization(fixture.ctx, orgID)
	if err != nil {
		t.Fatalf("ListPlatformLibrariesForOrganization: %v", err)
	}
	var foundPlatform, foundPrivate bool
	for _, item := range beforeList {
		if item.FolderID == platformFolderID {
			foundPlatform = true
			if item.Granted {
				t.Fatalf("platform folder %d unexpectedly granted initially", platformFolderID)
			}
		}
		if item.FolderID == privateFolderID {
			foundPrivate = true
		}
	}
	if !foundPlatform || foundPrivate {
		t.Fatalf("foundPlatform=%v foundPrivate=%v", foundPlatform, foundPrivate)
	}

	granted, err := store.GrantPlatformLibrary(fixture.ctx, orgID, platformFolderID, Actor{Service: "platform-test"})
	if err != nil || !granted.Library.Granted || granted.Library.Entitlement == nil || granted.Library.Entitlement.Status != EntitlementActive {
		t.Fatalf("GrantPlatformLibrary = %+v err=%v", granted, err)
	}
	assertOrgLibraryMirrorRow(t, fixture, orgID, platformFolderID, true)

	grantedAgain, err := store.GrantPlatformLibrary(fixture.ctx, orgID, platformFolderID, Actor{Service: "platform-test"})
	if err != nil || grantedAgain.PolicyRevision != granted.PolicyRevision || grantedAgain.Library.Entitlement.ID != granted.Library.Entitlement.ID {
		t.Fatalf("idempotent grant drifted: first=%+v second=%+v err=%v", granted, grantedAgain, err)
	}

	var groupID int64
	if err := fixture.pool.QueryRow(fixture.ctx, `INSERT INTO access_groups (organization_id, name, library_ids) VALUES ($1, 'Scoped Platform Library Group', ARRAY[$2::integer]) RETURNING id`, orgID, platformFolderID).Scan(&groupID); err != nil {
		t.Fatalf("create scoped access group: %v", err)
	}

	revoked, err := store.RevokePlatformLibrary(fixture.ctx, orgID, platformFolderID)
	if err != nil || !revoked.Revoked || revoked.AccessGroupsPruned != 1 || revoked.PolicyRevision != granted.PolicyRevision+1 {
		t.Fatalf("revoked = %+v err=%v", revoked, err)
	}
	assertOrgLibraryMirrorRow(t, fixture, orgID, platformFolderID, false)

	var remaining []int32
	if err := fixture.pool.QueryRow(fixture.ctx, `SELECT library_ids FROM access_groups WHERE id = $1`, groupID).Scan(&remaining); err != nil || remaining == nil || len(remaining) != 0 {
		t.Fatalf("pruned library_ids = %#v err=%v, want non-nil empty slice", remaining, err)
	}

	revokedAgain, err := store.RevokePlatformLibrary(fixture.ctx, orgID, platformFolderID)
	if err != nil || revokedAgain.Revoked || revokedAgain.PolicyRevision != revoked.PolicyRevision {
		t.Fatalf("idempotent revoke = %+v err=%v", revokedAgain, err)
	}
}
