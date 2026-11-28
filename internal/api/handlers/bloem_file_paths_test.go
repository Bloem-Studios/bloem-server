package handlers

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// profileGroups answers each profile's organization group; "" is the
// account's own group.
type profileGroups map[string]*access.GroupPolicy

func (g profileGroups) GetPolicyForUser(context.Context, int) (*access.GroupPolicy, error) {
	return g[""], nil
}

func (g profileGroups) ResolvePolicy(_ context.Context, subject access.GroupSubject) (*access.GroupPolicy, error) {
	return g[subject.ProfileID], nil
}

// A profile whose group masks metadata_curation off does not see on-disk
// paths, though its account's group grants curation: the curation gate
// refuses that profile, so paths follow it.
func TestFilePathsFollowTheProfilesGroup(t *testing.T) {
	curation := string(auth.PermissionMetadataCuration)
	groups := profileGroups{
		"":      {AllowedPermissions: []string{curation}},
		"child": {AllowedPermissions: []string{}},
		"adult": {AllowedPermissions: []string{curation}},
	}
	user := &models.User{ID: 7, Role: models.RoleUser, Enabled: true, Permissions: []string{curation}}
	ctx := tenancy.WithContext(t.Context(), tenancy.Context{OrganizationID: uuid.New(), AccountID: user.ID})
	for profile, want := range map[string]bool{"child": false, "adult": true} {
		scoped := access.SetScope(ctx, access.Scope{UserID: user.ID, ProfileID: profile})
		if got := hasMaskedMetadataCuration(scoped, user, BloemProfileScopedGroups(groups)); got != want {
			t.Errorf("profile %q sees file paths = %v, want %v", profile, got, want)
		}
	}
	// Without a validated tenant nothing is shown.
	if hasMaskedMetadataCuration(t.Context(), user, BloemProfileScopedGroups(groups)) {
		t.Error("file paths shown without a validated tenant")
	}
}
