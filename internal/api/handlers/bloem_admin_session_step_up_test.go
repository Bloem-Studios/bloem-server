package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
)

func adminSessionStepUpRequest(target string, claims *auth.Claims, body, profileID, profileToken string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if profileID != "" {
		req.Header.Set("X-Profile-Id", profileID)
	}
	if profileToken != "" {
		req.Header.Set("X-Profile-Token", profileToken)
	}
	return req.WithContext(middleware.SetClaims(req.Context(), claims))
}

// The exchange and its refresh mint nothing for a profile the step-up refuses,
// in either scope, and nothing at all when no step-up is wired.
func TestAdminContextSessionAppliesProfileStepUp(t *testing.T) {
	claims := &auth.Claims{UserID: 42, SessionID: "login-1", AccountIncarnationID: uuid.NewString(), SessionPurpose: models.SessionPurposeAccount}

	type seen struct{ profileID, token string }
	for _, tc := range []struct {
		name       string
		stepUp     AdminContextProfileStepUp
		wantStatus int
		wantError  string
	}{
		{name: "not wired", wantStatus: http.StatusServiceUnavailable, wantError: "tenant_unavailable"},
		{name: "not the primary profile", stepUp: func(context.Context, *auth.Claims, string, string) (bool, error) { return false, nil }, wantStatus: http.StatusForbidden, wantError: "forbidden"},
		{name: "primary PIN not proven", stepUp: func(context.Context, *auth.Claims, string, string) (bool, error) {
			return false, access.ErrProfileUnverified
		}, wantStatus: http.StatusForbidden, wantError: "profile_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, tokens, _, _, platform, orgID := newAdminSessionSecurityFixture()
			handler.SetProfileStepUp(tc.stepUp)
			requests := map[string]func() *httptest.ResponseRecorder{
				"platform": func() *httptest.ResponseRecorder {
					rec := httptest.NewRecorder()
					handler.HandleSession(rec, adminSessionStepUpRequest("/api/bloem/v2/admin/session", claims, `{"scope":"platform"}`, "child", ""))
					return rec
				},
				"organization": func() *httptest.ResponseRecorder {
					platform.admin = false
					rec := httptest.NewRecorder()
					handler.HandleSession(rec, adminSessionStepUpRequest("/api/bloem/v2/admin/session", claims, `{"scope":"organization","organization_id":"`+orgID.String()+`"}`, "child", ""))
					return rec
				},
				"refresh": func() *httptest.ResponseRecorder {
					rec := httptest.NewRecorder()
					handler.HandleRefresh(rec, adminSessionStepUpRequest("/api/bloem/v2/admin/session/refresh", claims, `{"scope":"platform"}`, "", ""))
					return rec
				},
			}
			for name, serve := range requests {
				rec := serve()
				if rec.Code != tc.wantStatus || decodeAdminSessionError(t, rec) != tc.wantError {
					t.Fatalf("%s: status=%d body=%s, want %d %s", name, rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
				}
			}
			if tokens.mintCalls != 0 {
				t.Fatalf("minted %d administrative contexts, want none", tokens.mintCalls)
			}
		})
	}

	t.Run("allowed sees the declared profile", func(t *testing.T) {
		handler, tokens, _, _, _, _ := newAdminSessionSecurityFixture()
		var got seen
		handler.SetProfileStepUp(func(_ context.Context, c *auth.Claims, profileID, token string) (bool, error) {
			if c != claims {
				t.Fatalf("step-up claims=%+v, want the request's", c)
			}
			got = seen{profileID, token}
			return true, nil
		})
		rec := httptest.NewRecorder()
		handler.HandleSession(rec, adminSessionStepUpRequest("/api/bloem/v2/admin/session", claims, `{"scope":"platform"}`, "primary", "pin-proof"))
		if rec.Code != http.StatusOK || tokens.mintCalls != 1 {
			t.Fatalf("status=%d mints=%d body=%s", rec.Code, tokens.mintCalls, rec.Body.String())
		}
		if got != (seen{"primary", "pin-proof"}) {
			t.Fatalf("step-up saw %+v", got)
		}
	})
}
