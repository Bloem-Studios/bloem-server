package auth

import (
	"errors"
	"testing"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/models"
)

// Email auto-match never links a provider identity to an organization
// administrator or owner. Bloem keeps that authority outside users.role, so
// Silo's admin exclusion alone let a verified email take over an organization
// administrator's account. An ordinary member still matches.
func TestEmailAutoMatchSkipsOrganizationAdministratorsDB(t *testing.T) {
	env := newExternalSignInEnv(t)
	env.setSetting(t, config.AuthEmailAutoMatchSettingKey, "true")
	yes := true
	ctx := t.Context()

	orgAdmin := env.localAccount(t, "match-org-admin", models.RoleUser)
	owner := env.localAccount(t, "match-org-owner", models.RoleUser)
	member := env.localAccount(t, "match-org-member", models.RoleUser)

	// The accounts sit in the default organization's group, so their
	// memberships are there: the administrator's with legacy_role admin.
	for account, role := range map[int]string{orgAdmin.ID: "admin", member.ID: "user", owner.ID: "user"} {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO organization_memberships (organization_id, account_id, status, legacy_role)
			SELECT id, $1, 'active', $2 FROM organizations WHERE is_default
			ON CONFLICT (organization_id, account_id) DO UPDATE SET legacy_role = EXCLUDED.legacy_role, status = 'active'`, account, role); err != nil {
			t.Fatal(err)
		}
	}
	var ownedOrg string
	if err := env.pool.QueryRow(ctx, `INSERT INTO organizations (slug, name, status, owner_account_id) VALUES ($1, $1, 'initializing', $2) RETURNING id::text`, env.name("owned-org"), owner.ID).Scan(&ownedOrg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1::uuid`, ownedOrg)
	})

	for _, target := range []*models.User{orgAdmin, owner} {
		identity := env.identity("idp-" + target.Username)
		identity.Email = target.Email
		identity.EmailVerified = &yes
		if _, err := env.resolve(t, identity, true, 0); !errors.Is(err, ErrEmailInUse) {
			t.Fatalf("%s: err = %v, want ErrEmailInUse", target.Username, err)
		}
		if after, _ := NewUserRepository(env.pool).GetByID(ctx, target.ID); !after.LocalPasswordLoginEnabled {
			t.Fatalf("%s lost its local password", target.Username)
		}
	}

	identity := env.identity("idp-" + member.Username)
	identity.Email = member.Email
	identity.EmailVerified = &yes
	if user, err := env.resolve(t, identity, true, 0); err != nil || user.ID != member.ID {
		t.Fatalf("ordinary member: resolved %+v, %v; want account %d", user, err, member.ID)
	}
}
