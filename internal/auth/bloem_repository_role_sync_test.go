package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Silo-Server/silo-server/internal/models"
)

type recordingRoleSyncExec struct {
	calls int
	sql   string
	args  []any
}

func (r *recordingRoleSyncExec) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.calls++
	r.sql = sql
	r.args = args
	return pgconn.CommandTag{}, nil
}

func TestSyncMembershipRoleScopesToDefaultOrganization(t *testing.T) {
	ctx := context.Background()

	noop := &recordingRoleSyncExec{}
	if err := syncMembershipRole(ctx, noop, 7, models.UpdateUserInput{}); err != nil {
		t.Fatalf("syncMembershipRole(nil role) error = %v", err)
	}
	if noop.calls != 0 {
		t.Fatalf("Exec calls for nil role = %d, want 0", noop.calls)
	}

	for _, tc := range []struct {
		role     string
		wantRole string
	}{
		{role: models.RoleAdmin, wantRole: models.RoleAdmin},
		{role: models.RoleUser, wantRole: "user"},
		{role: "moderator", wantRole: "user"},
	} {
		t.Run(tc.role, func(t *testing.T) {
			rec := &recordingRoleSyncExec{}
			role := tc.role
			if err := syncMembershipRole(ctx, rec, 42, models.UpdateUserInput{Role: &role}); err != nil {
				t.Fatalf("syncMembershipRole(%q) error = %v", tc.role, err)
			}
			if rec.calls != 1 {
				t.Fatalf("Exec calls = %d, want 1", rec.calls)
			}
			if !strings.Contains(rec.sql, "FROM organizations o") || !strings.Contains(rec.sql, "o.is_default = TRUE") {
				t.Fatalf("SQL does not scope membership role sync to default organization: %s", rec.sql)
			}
			if len(rec.args) != 2 || rec.args[0] != 42 || rec.args[1] != tc.wantRole {
				t.Fatalf("args = %#v, want [42 %q]", rec.args, tc.wantRole)
			}
		})
	}
}

func TestSyncMembershipRolePreservesNonDefaultOrganizationAdminDB(t *testing.T) {
	ctx := context.Background()
	pool := NewBloemAuthTestDatabase(t)
	users := NewUserRepository(pool)

	var defaultOrgID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM organizations WHERE is_default`).Scan(&defaultOrgID); err != nil {
		t.Fatalf("load default organization: %v", err)
	}
	defaultAccount, err := users.Create(ctx, models.CreateUserInput{
		Username: "default-admin-" + uuid.NewString()[:8],
		Email:    "default-admin-" + uuid.NewString()[:8] + "@example.test",
		Password: "role-sync-test-password",
		Role:     models.RoleAdmin,
	})
	if err != nil {
		t.Fatalf("create default org admin: %v", err)
	}

	nonDefaultOrgID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO organizations (id, slug, name, status, owner_account_id)
		VALUES ($1, $2, 'Non-default Role Sync Org', 'active', $3)`,
		nonDefaultOrgID, "role-sync-"+nonDefaultOrgID.String()[:8], defaultAccount.ID); err != nil {
		t.Fatalf("insert non-default organization: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO access_groups (organization_id, name, is_default)
		VALUES ($1, 'Default Group', true)`, nonDefaultOrgID); err != nil {
		t.Fatalf("insert non-default access group: %v", err)
	}

	nonDefaultCtx := withAccountCreationOrganization(ctx, nonDefaultOrgID)
	nonDefaultAccount, err := users.Create(nonDefaultCtx, models.CreateUserInput{
		Username: "tenant-admin-" + uuid.NewString()[:8],
		Email:    "tenant-admin-" + uuid.NewString()[:8] + "@example.test",
		Password: "role-sync-test-password",
		Role:     models.RoleAdmin,
	})
	if err != nil {
		t.Fatalf("create non-default org admin: %v", err)
	}

	userRole := models.RoleUser
	if err := users.Update(ctx, defaultAccount.ID, models.UpdateUserInput{Role: &userRole}); err != nil {
		t.Fatalf("demote default org account: %v", err)
	}
	if err := users.Update(ctx, nonDefaultAccount.ID, models.UpdateUserInput{Role: &userRole}); err != nil {
		t.Fatalf("demote non-default org platform role: %v", err)
	}

	var defaultMembershipRole, nonDefaultMembershipRole string
	if err := pool.QueryRow(ctx, `SELECT legacy_role FROM organization_memberships WHERE organization_id = $1 AND account_id = $2`,
		defaultOrgID, defaultAccount.ID).Scan(&defaultMembershipRole); err != nil {
		t.Fatalf("load default membership role: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT legacy_role FROM organization_memberships WHERE organization_id = $1 AND account_id = $2`,
		nonDefaultOrgID, nonDefaultAccount.ID).Scan(&nonDefaultMembershipRole); err != nil {
		t.Fatalf("load non-default membership role: %v", err)
	}

	if defaultMembershipRole != "user" {
		t.Fatalf("default org membership legacy_role = %q, want %q", defaultMembershipRole, "user")
	}
	if nonDefaultMembershipRole != models.RoleAdmin {
		t.Fatalf("non-default org membership legacy_role = %q, want %q preserved", nonDefaultMembershipRole, models.RoleAdmin)
	}
}
