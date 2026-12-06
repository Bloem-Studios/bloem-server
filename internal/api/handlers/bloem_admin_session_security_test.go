package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type stubAdminSessionTokens struct {
	mintCalls int
	last      auth.AdminContextClaims
}

func (s *stubAdminSessionTokens) Mint(claims auth.AdminContextClaims) (string, error) {
	s.mintCalls++
	s.last = claims
	return "admin-context-token", nil
}

func (s *stubAdminSessionTokens) Parse(token string) (auth.AdminContextClaims, error) {
	parsed := s.last
	parsed.ExpiresAt = time.Now().Add(15 * time.Minute)
	return parsed, nil
}

type stubAdminSessionResolver struct {
	calls int
	ctx   tenancy.Context
	err   error
}

func (s *stubAdminSessionResolver) Resolve(_ context.Context, _ int, _ *uuid.UUID, _ bool) (tenancy.Context, error) {
	s.calls++
	return s.ctx, s.err
}

type stubAdminSessionStore struct {
	membershipCalls int
	orgCalls        int
	membership      tenancy.Membership
	organization    tenancy.Organization
}

func (s *stubAdminSessionStore) GetMembership(_ context.Context, _ int, _ uuid.UUID) (tenancy.Membership, error) {
	s.membershipCalls++
	return s.membership, nil
}

func (s *stubAdminSessionStore) GetOrganization(_ context.Context, _ uuid.UUID) (tenancy.Organization, error) {
	s.orgCalls++
	return s.organization, nil
}

type stubAdminSessionPlatform struct {
	calls int
	admin bool
}

func (s *stubAdminSessionPlatform) IsPlatformAdmin(_ context.Context, _ int) (bool, error) {
	s.calls++
	return s.admin, nil
}

func newAdminSessionSecurityFixture() (*AdminContextSessionHandler, *stubAdminSessionTokens, *stubAdminSessionResolver, *stubAdminSessionStore, *stubAdminSessionPlatform, uuid.UUID) {
	orgID := uuid.New()
	membershipID := uuid.New()
	tokens := &stubAdminSessionTokens{}
	resolver := &stubAdminSessionResolver{
		ctx: tenancy.Context{
			AccountID:        42,
			OrganizationID:   orgID,
			MembershipID:     membershipID,
			PolicyRevision:   1,
			SecurityRevision: 1,
		},
	}
	store := &stubAdminSessionStore{
		membership: tenancy.Membership{
			ID:             membershipID,
			AccountID:      42,
			OrganizationID: orgID,
			Status:         tenancy.MembershipActive,
			LegacyRole:     "admin",
		},
		organization: tenancy.Organization{
			ID:     orgID,
			Name:   "North",
			Status: tenancy.OrganizationActive,
		},
	}
	platform := &stubAdminSessionPlatform{admin: true}
	handler := NewAdminContextSessionHandler(tokens, resolver, store, platform)
	return handler, tokens, resolver, store, platform, orgID
}

func serveAdminSessionRequest(handler *AdminContextSessionHandler, claims *auth.Claims, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session", strings.NewReader(body))
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	handler.HandleSession(rec, req)
	return rec
}

func decodeAdminSessionError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return payload.Error
}

func TestAdminContextSessionRejectsImpersonatedAndRemotePlaybackTokens(t *testing.T) {
	impersonatorID := 1
	incarnationID := uuid.NewString()

	tests := []struct {
		name       string
		claims     *auth.Claims
		body       func(orgID uuid.UUID) string
		wantStatus int
		wantError  string
	}{
		{
			name: "impersonated token on platform scope",
			claims: &auth.Claims{
				UserID:               42,
				SessionID:            "sess-imp-1",
				AccountIncarnationID: incarnationID,
				ImpersonatorUserID:   &impersonatorID,
			},
			body:       func(uuid.UUID) string { return `{"scope":"platform"}` },
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name: "impersonated token on organization scope",
			claims: &auth.Claims{
				UserID:               42,
				SessionID:            "sess-imp-2",
				AccountIncarnationID: incarnationID,
				ImpersonatorUserID:   &impersonatorID,
			},
			body: func(orgID uuid.UUID) string {
				return `{"scope":"organization","organization_id":"` + orgID.String() + `"}`
			},
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name: "impersonated token with support break-glass payload",
			claims: &auth.Claims{
				UserID:               42,
				SessionID:            "sess-imp-3",
				AccountIncarnationID: incarnationID,
				ImpersonatorUserID:   &impersonatorID,
			},
			body: func(orgID uuid.UUID) string {
				return `{"scope":"organization","organization_id":"` + orgID.String() + `","support":{"reason":"Investigating an organization issue"}}`
			},
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name: "remote playback session on platform scope",
			claims: &auth.Claims{
				UserID:               42,
				SessionID:            "sess-rp-1",
				AccountIncarnationID: incarnationID,
				SessionPurpose:       models.SessionPurposeRemotePlayback,
			},
			body:       func(uuid.UUID) string { return `{"scope":"platform"}` },
			wantStatus: http.StatusForbidden,
			wantError:  "session_purpose_forbidden",
		},
		{
			name: "remote playback session on organization scope",
			claims: &auth.Claims{
				UserID:               42,
				SessionID:            "sess-rp-2",
				AccountIncarnationID: incarnationID,
				SessionPurpose:       models.SessionPurposeRemotePlayback,
			},
			body: func(orgID uuid.UUID) string {
				return `{"scope":"organization","organization_id":"` + orgID.String() + `"}`
			},
			wantStatus: http.StatusForbidden,
			wantError:  "session_purpose_forbidden",
		},
		{
			name: "sessionless credential rejected with 401",
			claims: &auth.Claims{
				UserID:               42,
				AccountIncarnationID: incarnationID,
				TokenType:            auth.TokenTypeAPIKey,
			},
			body:       func(uuid.UUID) string { return `{"scope":"platform"}` },
			wantStatus: http.StatusUnauthorized,
			wantError:  "unauthorized",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler, tokens, resolver, store, platform, orgID := newAdminSessionSecurityFixture()
			rec := serveAdminSessionRequest(handler, tc.claims, tc.body(orgID))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if got := decodeAdminSessionError(t, rec); got != tc.wantError {
				t.Fatalf("error = %q, want %q", got, tc.wantError)
			}
			if tokens.mintCalls != 0 || resolver.calls != 0 || store.membershipCalls != 0 || store.orgCalls != 0 || platform.calls != 0 {
				t.Fatalf("rejected session touched downstream dependencies: mint=%d resolve=%d membership=%d org=%d platform=%d",
					tokens.mintCalls, resolver.calls, store.membershipCalls, store.orgCalls, platform.calls)
			}
		})
	}
}

func TestAdminContextSessionAllowsOwnLoginSession(t *testing.T) {
	incarnationID := uuid.NewString()
	claims := &auth.Claims{
		UserID:               42,
		SessionID:            "sess-own-1",
		AccountIncarnationID: incarnationID,
		SessionPurpose:       models.SessionPurposeAccount,
	}

	handler, tokens, _, _, _, orgID := newAdminSessionSecurityFixture()
	platformRec := serveAdminSessionRequest(handler, claims, `{"scope":"platform"}`)
	if platformRec.Code != http.StatusOK {
		t.Fatalf("platform status = %d, want 200 (body: %s)", platformRec.Code, platformRec.Body.String())
	}
	orgRec := serveAdminSessionRequest(handler, claims, `{"scope":"organization","organization_id":"`+orgID.String()+`"}`)
	if orgRec.Code != http.StatusOK {
		t.Fatalf("organization status = %d, want 200 (body: %s)", orgRec.Code, orgRec.Body.String())
	}
	if tokens.mintCalls != 2 {
		t.Fatalf("mintCalls = %d, want 2", tokens.mintCalls)
	}
}
