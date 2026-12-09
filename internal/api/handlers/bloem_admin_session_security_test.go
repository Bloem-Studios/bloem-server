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
	handler.SetProfileStepUp(allowAdminContextStepUp)
	return handler, tokens, resolver, store, platform, orgID
}

func allowAdminContextStepUp(context.Context, *auth.Claims, string, string) (bool, error) {
	return true, nil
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

type rejectedAdminSessionCase struct {
	name       string
	claims     *auth.Claims
	body       func(orgID uuid.UUID) string
	wantStatus int
	wantError  string
}

func rejectedAdminSessionCases() []rejectedAdminSessionCase {
	impersonatorID := 1
	incarnationID := uuid.NewString()
	orgBody := func(orgID uuid.UUID) string {
		return `{"scope":"organization","organization_id":"` + orgID.String() + `"}`
	}
	platformBody := func(uuid.UUID) string { return `{"scope":"platform"}` }

	return []rejectedAdminSessionCase{
		{
			name:       "impersonated token on platform scope",
			claims:     &auth.Claims{UserID: 42, SessionID: "sess-imp-1", AccountIncarnationID: incarnationID, ImpersonatorUserID: &impersonatorID},
			body:       platformBody,
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name:       "impersonated token on organization scope",
			claims:     &auth.Claims{UserID: 42, SessionID: "sess-imp-2", AccountIncarnationID: incarnationID, ImpersonatorUserID: &impersonatorID},
			body:       orgBody,
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name:   "impersonated token with support break-glass payload",
			claims: &auth.Claims{UserID: 42, SessionID: "sess-imp-3", AccountIncarnationID: incarnationID, ImpersonatorUserID: &impersonatorID},
			body: func(orgID uuid.UUID) string {
				return `{"scope":"organization","organization_id":"` + orgID.String() + `","support":{"reason":"Investigating an organization issue"}}`
			},
			wantStatus: http.StatusForbidden,
			wantError:  "impersonation_forbidden",
		},
		{
			name:       "remote playback session on platform scope",
			claims:     &auth.Claims{UserID: 42, SessionID: "sess-rp-1", AccountIncarnationID: incarnationID, SessionPurpose: models.SessionPurposeRemotePlayback},
			body:       platformBody,
			wantStatus: http.StatusForbidden,
			wantError:  "session_purpose_forbidden",
		},
		{
			name:       "remote playback session on organization scope",
			claims:     &auth.Claims{UserID: 42, SessionID: "sess-rp-2", AccountIncarnationID: incarnationID, SessionPurpose: models.SessionPurposeRemotePlayback},
			body:       orgBody,
			wantStatus: http.StatusForbidden,
			wantError:  "session_purpose_forbidden",
		},
		{
			name:       "sessionless credential rejected with 401",
			claims:     &auth.Claims{UserID: 42, AccountIncarnationID: incarnationID, TokenType: auth.TokenTypeAPIKey},
			body:       platformBody,
			wantStatus: http.StatusUnauthorized,
			wantError:  "unauthorized",
		},
	}
}

func TestAdminContextSessionRejectsImpersonatedAndRemotePlaybackTokens(t *testing.T) {
	for _, tc := range rejectedAdminSessionCases() {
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
	if platformRec.Code != http.StatusOK || platformRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("platform status = %d cache=%q (body: %s)", platformRec.Code, platformRec.Header().Get("Cache-Control"), platformRec.Body.String())
	}
	orgRec := serveAdminSessionRequest(handler, claims, `{"scope":"organization","organization_id":"`+orgID.String()+`"}`)
	if orgRec.Code != http.StatusOK || orgRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("organization status = %d cache=%q (body: %s)", orgRec.Code, orgRec.Header().Get("Cache-Control"), orgRec.Body.String())
	}
	if tokens.mintCalls != 2 {
		t.Fatalf("mintCalls = %d, want 2", tokens.mintCalls)
	}
}

func TestAdminContextSessionRefreshRejectsImpersonatedAndRemotePlaybackTokens(t *testing.T) {
	for _, tc := range rejectedAdminSessionCases() {
		t.Run(tc.name, func(t *testing.T) {
			handler, tokens, resolver, store, platform, orgID := newAdminSessionSecurityFixture()
			req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", strings.NewReader(tc.body(orgID)))
			req = req.WithContext(middleware.SetClaims(req.Context(), tc.claims))
			rec := httptest.NewRecorder()
			handler.HandleRefresh(rec, req)
			if rec.Code != tc.wantStatus || decodeAdminSessionError(t, rec) != tc.wantError {
				t.Fatalf("status=%d err=%q want %d %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
			}
			if tokens.mintCalls != 0 || resolver.calls != 0 || store.membershipCalls != 0 || store.orgCalls != 0 || platform.calls != 0 {
				t.Fatalf("rejected refresh touched downstream dependencies")
			}
		})
	}
}

func TestAdminContextSessionRefreshMintsFreshTokenFromBodyHeaderAndCookie(t *testing.T) {
	incarnation := uuid.New()
	claims := &auth.Claims{
		UserID: 42, SessionID: "sess-refresh-1", AccountIncarnationID: incarnation.String(), SessionPurpose: models.SessionPurposeAccount,
	}
	orgID := uuid.New()
	membershipID := uuid.New()
	realTokens := auth.NewAdminContextTokenService("refresh-handler-test-secret")
	resolver := &stubAdminSessionResolver{
		ctx: tenancy.Context{AccountID: 42, OrganizationID: orgID, MembershipID: membershipID, PolicyRevision: 5, SecurityRevision: 2},
	}
	store := &stubAdminSessionStore{
		membership:   tenancy.Membership{ID: membershipID, AccountID: 42, OrganizationID: orgID, Status: tenancy.MembershipActive, LegacyRole: "admin", SecurityRevision: 2},
		organization: tenancy.Organization{ID: orgID, Name: "North", Status: tenancy.OrganizationActive},
	}
	platform := &stubAdminSessionPlatform{admin: true}
	handler := NewAdminContextSessionHandler(realTokens, resolver, store, platform)
	handler.SetProfileStepUp(allowAdminContextStepUp)

	// 1. Refresh platform scope via JSON body.
	req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", strings.NewReader(`{"scope":"platform"}`))
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	handler.HandleRefresh(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("body refresh = %d cache=%q body=%s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}

	// 2. Mint an org token and refresh via X-Admin-Context-Token with empty body.
	orgToken, err := realTokens.Mint(auth.AdminContextClaims{
		AccountID: 42, AccountIncarnationID: incarnation, SessionID: "sess-refresh-1",
		Scope: auth.AdminScopeOrganization, OrganizationID: orgID, MembershipID: membershipID,
		PolicyRevision: 1, SecurityRevision: 2, EffectiveAuthority: "platform_admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	headerReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", nil)
	headerReq.Header.Set("X-Admin-Context-Token", "Bearer "+orgToken)
	headerReq = headerReq.WithContext(middleware.SetClaims(headerReq.Context(), claims))
	headerRec := httptest.NewRecorder()
	handler.HandleRefresh(headerRec, headerReq)
	if headerRec.Code != http.StatusOK || !strings.Contains(headerRec.Body.String(), `"policy_revision":5`) {
		t.Fatalf("header refresh = %d body=%s", headerRec.Code, headerRec.Body.String())
	}

	// 3. Refresh via admin session cookie with empty body.
	cookieReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", nil)
	cookieReq.AddCookie(&http.Cookie{Name: AdminContextCookieName, Value: orgToken})
	cookieReq = cookieReq.WithContext(middleware.SetClaims(cookieReq.Context(), claims))
	cookieRec := httptest.NewRecorder()
	handler.HandleRefresh(cookieRec, cookieReq)
	if cookieRec.Code != http.StatusOK {
		t.Fatalf("cookie refresh = %d body=%s", cookieRec.Code, cookieRec.Body.String())
	}
}

func TestAdminContextSessionRefreshRejectsCrossSessionNewSupportAndLostEligibility(t *testing.T) {
	incarnation := uuid.New()
	claims := &auth.Claims{
		UserID: 42, SessionID: "sess-owner", AccountIncarnationID: incarnation.String(), SessionPurpose: models.SessionPurposeAccount,
	}
	orgID := uuid.New()
	realTokens := auth.NewAdminContextTokenService("refresh-guard-test-secret")
	handler, _, resolver, _, platform, _ := newAdminSessionSecurityFixture()
	handler.tokens = realTokens

	// Cross-session token presented in cookie must be refused with 401 authorization_state_stale.
	otherSessionToken, err := realTokens.Mint(auth.AdminContextClaims{
		AccountID: 42, AccountIncarnationID: incarnation, SessionID: "sess-different", Scope: auth.AdminScopePlatform,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", nil)
	req.AddCookie(&http.Cookie{Name: AdminContextCookieName, Value: otherSessionToken})
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	handler.HandleRefresh(rec, req)
	if rec.Code != http.StatusUnauthorized || decodeAdminSessionError(t, rec) != "authorization_state_stale" {
		t.Fatalf("cross-session refresh = %d %s", rec.Code, rec.Body.String())
	}

	// Refresh cannot open a brand-new support access without an existing access_id.
	req = httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", strings.NewReader(`{"scope":"organization","organization_id":"`+orgID.String()+`","support":{"reason":"Trying to open new support via refresh"}}`))
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec = httptest.NewRecorder()
	handler.HandleRefresh(rec, req)
	if rec.Code != http.StatusBadRequest || decodeAdminSessionError(t, rec) != "invalid_request" {
		t.Fatalf("new support on refresh = %d %s", rec.Code, rec.Body.String())
	}

	// Revoked platform eligibility fails live re-validation with 403.
	platform.admin = false
	req = httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", strings.NewReader(`{"scope":"platform"}`))
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec = httptest.NewRecorder()
	handler.HandleRefresh(rec, req)
	if rec.Code != http.StatusForbidden || decodeAdminSessionError(t, rec) != "insufficient_platform_authority" {
		t.Fatalf("revoked platform refresh = %d %s", rec.Code, rec.Body.String())
	}

	// Suspended organization fails live re-validation with 403.
	resolver.err = tenancy.ErrTenantSuspended
	req = httptest.NewRequest(http.MethodPost, "/api/bloem/v2/admin/session/refresh", strings.NewReader(`{"scope":"organization","organization_id":"`+orgID.String()+`"}`))
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec = httptest.NewRecorder()
	handler.HandleRefresh(rec, req)
	if rec.Code != http.StatusForbidden || decodeAdminSessionError(t, rec) != "organization_suspended" {
		t.Fatalf("suspended org refresh = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminContextSessionDeleteGuardsAndClearsCookie(t *testing.T) {
	handler, _, _, _, _, _ := newAdminSessionSecurityFixture()

	for _, tc := range rejectedAdminSessionCases() {
		t.Run("rejects/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodDelete, "/api/bloem/v2/admin/session", nil)
			req = req.WithContext(middleware.SetClaims(req.Context(), tc.claims))
			rec := httptest.NewRecorder()
			handler.HandleDelete(rec, req)
			if rec.Code != tc.wantStatus || decodeAdminSessionError(t, rec) != tc.wantError {
				t.Fatalf("status=%d body=%s want %d %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatalf("rejected delete set cookies: %+v", rec.Result().Cookies())
			}
		})
	}

	claims := &auth.Claims{
		UserID: 42, SessionID: "sess-logout-1", AccountIncarnationID: uuid.NewString(), SessionPurpose: models.SessionPurposeAccount,
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/bloem/v2/admin/session", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req = req.WithContext(middleware.SetClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	handler.HandleDelete(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("delete status=%d cache=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != AdminContextCookieName || cookies[0].MaxAge != -1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Path != "/api/bloem/v2/admin" {
		t.Fatalf("delete cookies = %+v", cookies)
	}
}
