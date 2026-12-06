package auth

import (
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/permissioncatalog"
)

func TestAccessAdultPermissionAssignableButNotDefault(t *testing.T) {
	normalized, err := NormalizePermissions([]string{permissioncatalog.AccessAdult})
	if err != nil {
		t.Fatalf("NormalizePermissions(%q) error = %v", permissioncatalog.AccessAdult, err)
	}
	if !slices.Equal(normalized, []string{permissioncatalog.AccessAdult}) {
		t.Fatalf("NormalizePermissions = %v, want [%s]", normalized, permissioncatalog.AccessAdult)
	}
	if slices.Contains(DefaultUserPermissions(), permissioncatalog.AccessAdult) {
		t.Fatal("access_adult must not be in DefaultUserPermissions")
	}
	if !slices.Contains(AssignablePermissions(), permissioncatalog.AccessAdult) {
		t.Fatal("access_adult must be present in AssignablePermissions")
	}
}

func TestAccessAdultExcludedFromPreviewAndBrowseOnlyPolicies(t *testing.T) {
	user := &models.User{
		ID:          1,
		Role:        models.RoleUser,
		Enabled:     true,
		Permissions: []string{permissioncatalog.AccessAdult, permissioncatalog.WatchLiveTV},
	}

	previewPolicy := access.ApplyGroupPolicy(user, &access.GroupPolicy{
		ID:                 1,
		PreviewOnly:        true,
		AllowedPermissions: []string{permissioncatalog.AccessAdult},
	})
	if slices.Contains(previewPolicy.Permissions, permissioncatalog.AccessAdult) {
		t.Fatalf("preview-only policy must not include access_adult: %v", previewPolicy.Permissions)
	}
	if !previewPolicy.PreviewOnly {
		t.Fatal("expected PreviewOnly=true for preview group")
	}

	browseOnlyPolicy := access.ApplyGroupPolicy(user, &access.GroupPolicy{
		ID:                 2,
		PlaybackAllowed:    false,
		AllowedPermissions: []string{},
	})
	if slices.Contains(browseOnlyPolicy.Permissions, permissioncatalog.AccessAdult) {
		t.Fatalf("browse-only policy must not include access_adult: %v", browseOnlyPolicy.Permissions)
	}
	if browseOnlyPolicy.PlaybackAllowed {
		t.Fatal("expected PlaybackAllowed=false for browse-only group")
	}
}
