package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type platformOrgLibraryStoreStub struct {
	gotOrgID    uuid.UUID
	gotFolderID int64
	gotActor    resourcetenancy.Actor

	listResult   []resourcetenancy.PlatformLibraryGrant
	grantResult  resourcetenancy.PlatformLibraryGrantResult
	revokeResult resourcetenancy.PlatformLibraryRevokeResult
	err          error
}

func (s *platformOrgLibraryStoreStub) ListPlatformLibrariesForOrganization(_ context.Context, orgID uuid.UUID) ([]resourcetenancy.PlatformLibraryGrant, error) {
	s.gotOrgID = orgID
	return s.listResult, s.err
}

func (s *platformOrgLibraryStoreStub) GrantPlatformLibrary(_ context.Context, orgID uuid.UUID, folderID int64, actor resourcetenancy.Actor) (resourcetenancy.PlatformLibraryGrantResult, error) {
	s.gotOrgID = orgID
	s.gotFolderID = folderID
	s.gotActor = actor
	return s.grantResult, s.err
}

func (s *platformOrgLibraryStoreStub) RevokePlatformLibrary(_ context.Context, orgID uuid.UUID, folderID int64) (resourcetenancy.PlatformLibraryRevokeResult, error) {
	s.gotOrgID = orgID
	s.gotFolderID = folderID
	return s.revokeResult, s.err
}

func newPlatformOrgLibrariesRouter(h *BloemPlatformOrgLibrariesHandler) chi.Router {
	r := chi.NewRouter()
	r.Get(NativeAPIPrefix+"/admin/platform/organizations/{organization_id}/libraries", h.HandleList)
	r.Put(NativeAPIPrefix+"/admin/platform/organizations/{organization_id}/libraries/{folder_id}", h.HandleGrant)
	r.Delete(NativeAPIPrefix+"/admin/platform/organizations/{organization_id}/libraries/{folder_id}", h.HandleRevoke)
	return r
}

func withPlatformAdminContext(req *http.Request, accountID int) *http.Request {
	return req.WithContext(apimw.SetAdminContextClaims(req.Context(), auth.AdminContextClaims{
		Scope:     auth.AdminScopePlatform,
		AccountID: accountID,
	}))
}

func TestBloemPlatformOrgLibrariesRequiresPlatformAuthority(t *testing.T) {
	orgID := uuid.New()
	h := NewBloemPlatformOrgLibrariesHandler(&platformOrgLibraryStoreStub{})
	router := newPlatformOrgLibrariesRouter(h)

	for _, tc := range []struct {
		name   string
		method string
		path   string
		ctxReq func(*http.Request) *http.Request
	}{
		{
			name:   "unauthenticated list",
			method: http.MethodGet,
			path:   NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries",
			ctxReq: func(r *http.Request) *http.Request { return r },
		},
		{
			name:   "organization admin cannot grant",
			method: http.MethodPut,
			path:   NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/7",
			ctxReq: func(r *http.Request) *http.Request {
				return r.WithContext(apimw.SetAdminContextClaims(r.Context(), auth.AdminContextClaims{
					Scope:          auth.AdminScopeOrganization,
					AccountID:      10,
					OrganizationID: orgID,
				}))
			},
		},
		{
			name:   "scoped api key cannot revoke",
			method: http.MethodDelete,
			path:   NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/7",
			ctxReq: func(r *http.Request) *http.Request {
				return r.WithContext(apimw.SetClaims(r.Context(), &auth.Claims{
					UserID:       10,
					Role:         "admin",
					TokenType:    auth.TokenTypeAPIKey,
					APIKeyScopes: []string{"users:write"},
				}))
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.ctxReq(httptest.NewRequest(tc.method, tc.path, nil))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d body = %s, want 403", rec.Code, rec.Body.String())
			}
		})
	}
}

func newPlatformOrgLibraryHappyFixture(orgID uuid.UUID) *platformOrgLibraryStoreStub {
	return &platformOrgLibraryStoreStub{
		listResult: []resourcetenancy.PlatformLibraryGrant{
			{
				FolderID: 10, Name: "Movies", Type: "movies", Granted: true,
				Entitlement: &resourcetenancy.LibraryEntitlement{
					ID: uuid.New(), OrganizationID: orgID, Status: resourcetenancy.EntitlementActive, SecurityRevision: 1,
				},
			},
			{FolderID: 11, Name: "Shows", Type: "shows", Granted: false},
		},
		grantResult: resourcetenancy.PlatformLibraryGrantResult{
			Library: resourcetenancy.PlatformLibraryGrant{
				FolderID: 11, Name: "Shows", Type: "shows", Granted: true,
				Entitlement: &resourcetenancy.LibraryEntitlement{
					ID: uuid.New(), OrganizationID: orgID, Status: resourcetenancy.EntitlementActive, SecurityRevision: 1,
				},
			},
			PolicyRevision: 5,
		},
		revokeResult: resourcetenancy.PlatformLibraryRevokeResult{
			FolderID: 11, Revoked: true, AccessGroupsPruned: 2, UsersPruned: 1, PolicyRevision: 6,
		},
	}
}

func TestBloemPlatformOrgLibrariesListGrantRevokeHappyPath(t *testing.T) {
	orgID := uuid.New()
	store := newPlatformOrgLibraryHappyFixture(orgID)
	router := newPlatformOrgLibrariesRouter(NewBloemPlatformOrgLibrariesHandler(store))

	// GET list
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatformAdminContext(
		httptest.NewRequest(http.MethodGet, NativeAPIPrefix+"/admin/platform/organizations/"+orgID.String()+"/libraries", nil),
		42,
	))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d body = %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Libraries []resourcetenancy.PlatformLibraryGrant `json:"libraries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if store.gotOrgID != orgID || len(listResp.Libraries) != 2 || !listResp.Libraries[0].Granted || listResp.Libraries[1].Granted {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// PUT grant
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatformAdminContext(
		httptest.NewRequest(http.MethodPut, NativeAPIPrefix+"/admin/platform/organizations/"+orgID.String()+"/libraries/11", nil),
		42,
	))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d body = %s", rec.Code, rec.Body.String())
	}
	if store.gotOrgID != orgID || store.gotFolderID != 11 || store.gotActor.AccountID == nil || *store.gotActor.AccountID != 42 {
		t.Fatalf("grant args = org:%s folder:%d actor:%+v", store.gotOrgID, store.gotFolderID, store.gotActor)
	}
	var grantResp resourcetenancy.PlatformLibraryGrantResult
	if err := json.Unmarshal(rec.Body.Bytes(), &grantResp); err != nil {
		t.Fatal(err)
	}
	if !grantResp.Library.Granted || grantResp.PolicyRevision != 5 {
		t.Fatalf("grantResp = %+v", grantResp)
	}

	// DELETE revoke
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatformAdminContext(
		httptest.NewRequest(http.MethodDelete, NativeAPIPrefix+"/admin/platform/organizations/"+orgID.String()+"/libraries/11", nil),
		42,
	))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE status = %d body = %s", rec.Code, rec.Body.String())
	}
	var revokeResp resourcetenancy.PlatformLibraryRevokeResult
	if err := json.Unmarshal(rec.Body.Bytes(), &revokeResp); err != nil {
		t.Fatal(err)
	}
	if !revokeResp.Revoked || revokeResp.AccessGroupsPruned != 2 || revokeResp.UsersPruned != 1 || revokeResp.PolicyRevision != 6 {
		t.Fatalf("revokeResp = %+v", revokeResp)
	}
}

func TestBloemPlatformOrgLibrariesErrorMappingAndInputValidation(t *testing.T) {
	orgID := uuid.New()

	for _, tc := range []struct {
		name       string
		method     string
		path       string
		storeErr   error
		wantStatus int
	}{
		{
			name:       "invalid organization uuid",
			method:     http.MethodGet,
			path:       NativeAPIPrefix + "/admin/platform/organizations/not-a-uuid/libraries",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "non-positive folder id",
			method:     http.MethodPut,
			path:       NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/0",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "missing organization",
			method:     http.MethodGet,
			path:       NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries",
			storeErr:   tenancy.ErrOrganizationNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "missing folder",
			method:     http.MethodPut,
			path:       NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/99",
			storeErr:   resourcetenancy.ErrResourceHidden,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "private organization library rejected",
			method:     http.MethodPut,
			path:       NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/99",
			storeErr:   resourcetenancy.ErrNotPlatformLibrary,
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "store unavailable",
			method:     http.MethodDelete,
			path:       NativeAPIPrefix + "/admin/platform/organizations/" + orgID.String() + "/libraries/99",
			storeErr:   errors.New("db down"),
			wantStatus: http.StatusServiceUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := newPlatformOrgLibrariesRouter(NewBloemPlatformOrgLibrariesHandler(&platformOrgLibraryStoreStub{err: tc.storeErr}))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, withPlatformAdminContext(httptest.NewRequest(tc.method, tc.path, nil), 7))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d body = %s, want %d", rec.Code, rec.Body.String(), tc.wantStatus)
			}
		})
	}
}
