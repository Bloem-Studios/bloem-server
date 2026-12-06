package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type stubOrgLimitsUpdater struct {
	lastID         uuid.UUID
	lastSlots      int
	lastTranscodes int
	resp           tenancy.TenantOrganization
	err            error
}

func (s *stubOrgLimitsUpdater) UpdateOrganizationLimits(_ context.Context, id uuid.UUID, slots, transcodes int) (tenancy.TenantOrganization, error) {
	s.lastID = id
	s.lastSlots = slots
	s.lastTranscodes = transcodes
	if s.err != nil {
		return tenancy.TenantOrganization{}, s.err
	}
	out := s.resp
	out.ID = id
	out.Slots = slots
	out.Transcodes = transcodes
	return out, nil
}

func TestCanonicalOrganizationLimitsRoutesUnit(t *testing.T) {
	orgID := uuid.New()
	stub := &stubOrgLimitsUpdater{
		resp: tenancy.TenantOrganization{
			Name:      "UI Created Org",
			SlotsUsed: 3,
		},
	}
	handler := &AdminTenantsHandler{limits: stub}

	router := chi.NewRouter()
	router.Patch("/api/bloem/v2/admin/platform/organizations/{id}/limits", handler.HandleUpdateLimits)
	router.Patch("/api/bloem/v2/admin/platform/tenants/{id}/limits", handler.HandleUpdateLimits)

	cases := []struct {
		name  string
		path  string
		setup func(ctx context.Context) context.Context
	}{
		{
			name: "canonical organizations route with platform admin session",
			path: "/api/bloem/v2/admin/platform/organizations/" + orgID.String() + "/limits",
			setup: func(ctx context.Context) context.Context {
				return apimw.SetAdminContextClaims(ctx, auth.AdminContextClaims{
					Scope:     auth.AdminScopePlatform,
					AccountID: 1,
				})
			},
		},
		{
			name: "canonical organizations route with storefront API key",
			path: "/api/bloem/v2/admin/platform/organizations/" + orgID.String() + "/limits",
			setup: func(ctx context.Context) context.Context {
				return apimw.SetClaims(ctx, &auth.Claims{
					UserID:    1,
					Role:      "admin",
					TokenType: auth.TokenTypeAPIKey,
				})
			},
		},
		{
			name: "storefront tenants alias route",
			path: "/api/bloem/v2/admin/platform/tenants/" + orgID.String() + "/limits",
			setup: func(ctx context.Context) context.Context {
				return apimw.SetClaims(ctx, &auth.Claims{
					UserID:    1,
					Role:      "admin",
					TokenType: auth.TokenTypeAPIKey,
				})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, tc.path, strings.NewReader(`{"slots":12,"transcodes":5}`))
			req = req.WithContext(tc.setup(req.Context()))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
			}
			if stub.lastID != orgID || stub.lastSlots != 12 || stub.lastTranscodes != 5 {
				t.Fatalf("captured = (%s, %d, %d)", stub.lastID, stub.lastSlots, stub.lastTranscodes)
			}
			var got tenantResponse
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.TenantID != orgID.String() || got.Limits.Slots != 12 || got.Limits.Transcodes != 5 || got.Usage.SlotsUsed != 3 {
				t.Fatalf("response = %+v", got)
			}
		})
	}

	t.Run("rejects invalid uuid and invalid limits", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/bloem/v2/admin/platform/organizations/not-a-uuid/limits", strings.NewReader(`{"slots":5,"transcodes":1}`)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("invalid uuid status = %d, want 404", rec.Code)
		}

		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/bloem/v2/admin/platform/organizations/"+orgID.String()+"/limits", strings.NewReader(`{"slots":0,"transcodes":1}`)))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("slots=0 status = %d, want 422", rec.Code)
		}
	})
}

func TestOrganizationPathParamResolutionUnit(t *testing.T) {
	orgID := uuid.NewString()

	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rctx1 := chi.NewRouteContext()
	rctx1.URLParams.Add("id", orgID)
	r1 = r1.WithContext(context.WithValue(r1.Context(), chi.RouteCtxKey, rctx1))
	if got := organizationPathParam(r1, "id", "organization_id"); got != orgID {
		t.Fatalf("chi id = %q, want %q", got, orgID)
	}

	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rctx2 := chi.NewRouteContext()
	rctx2.URLParams.Add("organization_id", orgID)
	r2 = r2.WithContext(context.WithValue(r2.Context(), chi.RouteCtxKey, rctx2))
	if got := organizationPathParam(r2, "id", "organization_id"); got != orgID {
		t.Fatalf("chi organization_id = %q, want %q", got, orgID)
	}

	r3 := httptest.NewRequest(http.MethodGet, "/", nil)
	r3.SetPathValue("id", orgID)
	if got := organizationPathParam(r3, "id", "organization_id"); got != orgID {
		t.Fatalf("PathValue id = %q, want %q", got, orgID)
	}
}
