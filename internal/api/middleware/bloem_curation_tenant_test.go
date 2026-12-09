package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/policy"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type fixedTenantCeiling struct {
	ids []int
	err error
}

func (c fixedTenantCeiling) AvailableMediaFolderIDs(context.Context, tenancy.Context) ([]int, error) {
	return c.ids, c.err
}

// fixedLibraryGroups is a tenant-scoped provider whose group names libraries.
type fixedLibraryGroups struct{ libraries []int }

func (p fixedLibraryGroups) GetPolicyForUser(context.Context, int) (*access.GroupPolicy, error) {
	return nil, errors.New("tenant-scoped provider asked for an account-level policy")
}

func (p fixedLibraryGroups) ResolvePolicy(context.Context, access.GroupSubject) (*access.GroupPolicy, error) {
	group := access.NoGroupPolicy()
	group.LibraryIDs = p.libraries
	return &group, nil
}

// A delegated curator is held to the organization's libraries: an
// unrestricted group reaches the organization's folders and no other, and a
// group naming another organization's folder loses it. Folder 3 is the
// organization's, folder 4 another organization's.
func TestCurationGateBoundsCuratorsByTheTenantCeiling(t *testing.T) {
	curator := &models.User{ID: 7, Role: "user", Enabled: true, Permissions: []string{policy.PermissionMetadataCuration}}
	tests := []struct {
		name      string
		claims    *auth.Claims
		groupLibs []int
		ceiling   TenantLibraryCeiling
		noTenant  bool
		target    []int
		wantCode  int
		wantScope []int
	}{
		{name: "unrestricted group, foreign item", groupLibs: nil, target: []int{4}, wantCode: http.StatusForbidden},
		{name: "unrestricted group, item in both", groupLibs: nil, target: []int{3, 4}, wantCode: http.StatusForbidden},
		{name: "unrestricted group, own item", groupLibs: nil, target: []int{3}, wantCode: http.StatusNoContent, wantScope: []int{3}},
		{name: "group names a foreign folder", groupLibs: []int{4}, target: []int{4}, wantCode: http.StatusForbidden},
		{name: "group names own folder", groupLibs: []int{3, 4}, target: []int{3}, wantCode: http.StatusNoContent, wantScope: []int{3}},
		{name: "no tenant", noTenant: true, target: []int{3}, wantCode: http.StatusForbidden},
		{name: "ceiling read fails", ceiling: fixedTenantCeiling{err: errors.New("down")}, target: []int{3}, wantCode: http.StatusForbidden},
		{name: "empty ceiling", ceiling: fixedTenantCeiling{ids: []int{}}, target: []int{3}, wantCode: http.StatusForbidden},
		{name: "acting admin keeps full reach", claims: adminClaims(), target: []int{4}, wantCode: http.StatusNoContent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ceiling := test.ceiling
			if ceiling == nil {
				ceiling = fixedTenantCeiling{ids: []int{3}}
			}
			claims := test.claims
			if claims == nil {
				claims = userClaims()
			}
			gate := NewPolicyPermissionMiddleware(
				fakePermissionUserLoader{user: curator},
				fakeTargetLibraryResolver{ids: test.target},
				primaryChecker(true, true, nil),
				nil,
				newMiddlewarePolicyPDP(t),
				fixedLibraryGroups{libraries: test.groupLibs},
			).BoundCurationToTenant(ceiling)
			var gotScope []int
			reached := false
			next := gate.RequireMetadataCurationForItem(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				if scope, ok := access.MetadataCurationScopeFrom(r.Context()); ok {
					gotScope = scope.LibraryIDs
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPatch, "/admin/items/item-1/metadata", nil)
			req.Header.Set("X-Profile-Id", "profile-7")
			ctx := SetClaims(req.Context(), claims)
			if !test.noTenant {
				ctx = tenancy.WithContext(ctx, middlewareResolvedTenant(7))
			}
			routeCtx := chi.NewRouteContext()
			routeCtx.URLParams.Add("id", "item-1")
			ctx = context.WithValue(ctx, chi.RouteCtxKey, routeCtx)
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, req.WithContext(ctx))
			if rec.Code != test.wantCode {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, test.wantCode, rec.Body.String())
			}
			if reached != (test.wantCode == http.StatusNoContent) {
				t.Fatalf("handler reached = %v with status %d", reached, rec.Code)
			}
			if !reflect.DeepEqual(gotScope, test.wantScope) {
				t.Fatalf("curation scope = %v, want %v", gotScope, test.wantScope)
			}
		})
	}
}

// The Metadata Manager listing records the bounded list, never nil, so the
// listing predicate always applies to a delegated curator.
func TestCurationListingScopeIsTheTenantCeiling(t *testing.T) {
	curator := &models.User{ID: 7, Role: "user", Enabled: true, Permissions: []string{policy.PermissionMetadataCuration}}
	for _, test := range []struct {
		name    string
		ceiling []int
		want    []int
	}{
		{name: "unrestricted group", ceiling: []int{3, 5}, want: []int{3, 5}},
		{name: "empty ceiling", ceiling: []int{}, want: []int{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			gate := NewPolicyPermissionMiddleware(
				fakePermissionUserLoader{user: curator}, nil, nil, nil,
				newMiddlewarePolicyPDP(t),
				fixedLibraryGroups{},
			).BoundCurationToTenant(fixedTenantCeiling{ids: test.ceiling})
			var got *access.MetadataCurationScope
			next := gate.RequireMetadataCurationLibraries(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if scope, ok := access.MetadataCurationScopeFrom(r.Context()); ok {
					got = &scope
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "/admin/metadata/items", nil)
			ctx := tenancy.WithContext(SetClaims(req.Context(), userClaims()), middlewareResolvedTenant(7))
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, req.WithContext(ctx))
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want no content; body %s", rec.Code, rec.Body.String())
			}
			if got == nil || got.LibraryIDs == nil || !reflect.DeepEqual(got.LibraryIDs, test.want) {
				t.Fatalf("scope = %+v, want non-nil libraries %v", got, test.want)
			}
		})
	}
}
