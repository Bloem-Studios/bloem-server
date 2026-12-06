package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type stubAdminContextAuthorizer struct {
	calls          int
	gotAccountID   int
	gotSessionID   string
	gotScope       string
	gotOrgID       uuid.UUID
	state          tenancy.AdminContextAuthorization
	err            error
}

func (s *stubAdminContextAuthorizer) AuthorizeAdminContext(_ context.Context, accountID int, sessionID string, scope string, orgID uuid.UUID) (tenancy.AdminContextAuthorization, error) {
	s.calls++
	s.gotAccountID = accountID
	s.gotSessionID = sessionID
	s.gotScope = scope
	s.gotOrgID = orgID
	return s.state, s.err
}

type stubSupportValidator struct {
	calls          int
	policyRevision int64
	err            error
}

func (s *stubSupportValidator) ValidateSupportAccess(_ context.Context, _, _ uuid.UUID, _ int, _ string) (int64, error) {
	s.calls++
	return s.policyRevision, s.err
}

// Authorize is what a connection that outlives its request (the organization
// live socket) revalidates with. It must hold and refuse exactly as Require
// does, and tell a pass that stopped holding from a check that could not run.
//
//nolint:funlen // one table of every way a pass stops holding, with the fixtures it needs
func TestAdminContextAuthorize(t *testing.T) {
	organizationID := uuid.MustParse("10000000-0000-0000-0000-000000000001")
	membershipID := uuid.MustParse("20000000-0000-0000-0000-000000000002")
	incarnation := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	claims := auth.AdminContextClaims{
		AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session", Scope: auth.AdminScopeOrganization,
		OrganizationID: organizationID, MembershipID: membershipID, PolicyRevision: 7, SecurityRevision: 11,
		EffectiveAuthority: "organization_admin",
	}
	resolved := tenancy.Context{AccountID: 41, OrganizationID: organizationID, MembershipID: membershipID, PolicyRevision: 7, SecurityRevision: 11}
	membership := tenancy.Membership{ID: membershipID, OrganizationID: organizationID, AccountID: 41, Status: tenancy.MembershipActive, LegacyRole: "admin", SecurityRevision: 11}

	build := func(resolver *adminContextResolverStub, members *adminContextMembershipStoreStub, platform auth.PlatformAdminAuthorizer, sessions SessionValidator) *AdminContextMiddleware {
		return NewAdminContextMiddleware(auth.NewAdminContextTokenService("authorize-test-secret"), resolver, members, platform, sessions)
	}

	t.Run("holds and returns the handler context", func(t *testing.T) {
		m := build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
		ctx, refusal := m.Authorize(context.Background(), claims)
		if refusal != nil {
			t.Fatalf("refused: %+v", refusal)
		}
		tenant, ok := tenancy.FromContext(ctx)
		got, claimed := GetAdminContextClaims(ctx)
		if !ok || tenant != resolved || !claimed || got.OrganizationID != organizationID {
			t.Fatalf("context = %+v %v %+v %v", tenant, ok, got, claimed)
		}
	})

	lost := map[string]struct {
		mutate func(*auth.AdminContextClaims)
		m      func() *AdminContextMiddleware
		status int
		code   string
	}{
		"session revoked": {
			m: func() *AdminContextMiddleware {
				return build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: false})
			},
			status: http.StatusUnauthorized, code: "authorization_state_stale",
		},
		"membership revision moved": {
			m: func() *AdminContextMiddleware {
				moved := resolved
				moved.SecurityRevision = 12
				return build(&adminContextResolverStub{tenant: moved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
			},
			status: http.StatusUnauthorized, code: "authorization_state_stale",
		},
		"no longer an administrator": {
			m: func() *AdminContextMiddleware {
				member := membership
				member.LegacyRole = "user"
				return build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: member}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
			},
			status: http.StatusUnauthorized, code: "authorization_state_stale",
		},
		"membership suspended": {
			m: func() *AdminContextMiddleware {
				member := membership
				member.Status = tenancy.MembershipSuspended
				return build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: member}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
			},
			status: http.StatusUnauthorized, code: "authorization_state_stale",
		},
		"organization suspended": {
			m: func() *AdminContextMiddleware {
				return build(&adminContextResolverStub{err: tenancy.ErrTenantSuspended}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
			},
			status: http.StatusForbidden, code: "organization_suspended",
		},
		"no session id": {
			mutate: func(c *auth.AdminContextClaims) { c.SessionID = "" },
			m: func() *AdminContextMiddleware {
				return build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
			},
			status: http.StatusUnauthorized, code: "tenant_session_required",
		},
	}
	for name, tc := range lost {
		t.Run(name, func(t *testing.T) {
			c := claims
			if tc.mutate != nil {
				tc.mutate(&c)
			}
			_, refusal := tc.m().Authorize(context.Background(), c)
			if refusal == nil || refusal.Status != tc.status || refusal.Code != tc.code {
				t.Fatalf("refusal = %+v, want %d %s", refusal, tc.status, tc.code)
			}
			if refusal.Transient() {
				t.Fatalf("%s is a lost pass, not a failed check", name)
			}
		})
	}

	t.Run("a failed check is transient, not a lost pass", func(t *testing.T) {
		m := build(&adminContextResolverStub{err: errors.New("database down")}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{}, fixedSessionValidator{valid: true})
		_, refusal := m.Authorize(context.Background(), claims)
		if refusal == nil || refusal.Status != http.StatusServiceUnavailable || !refusal.Transient() {
			t.Fatalf("refusal = %+v", refusal)
		}
		m = build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{err: errors.New("down")}, fixedSessionValidator{valid: true})
		if _, refusal := m.Authorize(context.Background(), claims); refusal == nil || !refusal.Transient() {
			t.Fatalf("an unavailable operator check = %+v", refusal)
		}
	})

	t.Run("a platform pass cannot be mistaken for an organization one", func(t *testing.T) {
		platform := claims
		platform.Scope = auth.AdminScopePlatform
		m := build(&adminContextResolverStub{tenant: resolved}, &adminContextMembershipStoreStub{membership: membership}, adminContextPlatformAuthorizerStub{allowed: true}, fixedSessionValidator{valid: true})
		ctx, refusal := m.Authorize(context.Background(), platform)
		if refusal != nil {
			t.Fatalf("refused: %+v", refusal)
		}
		// Authorized, but with no tenant: the organization routes' own scope
		// check, which the live ticket route repeats, is what refuses it.
		if _, ok := tenancy.FromContext(ctx); ok {
			t.Fatal("a platform pass carries a tenant context")
		}
	})
}

// The refusal a REST route writes and the one a connection closes on are the
// same value.
func TestTenantResolveRefusalMatchesTheWriter(t *testing.T) {
	for _, err := range []error{tenancy.ErrTenantSuspended, tenancy.ErrTenantNotFoundOrHidden, tenancy.ErrOwnershipResolutionRequired, errors.New("other")} {
		refusal := tenantResolveRefusal(err)
		rec := httptest.NewRecorder()
		writeTenantResolveError(rec, err)
		if rec.Code != refusal.Status || !strings.Contains(rec.Body.String(), `"`+refusal.Code+`"`) {
			t.Errorf("%v: writer answered %d %s, refusal is %+v", err, rec.Code, rec.Body.String(), refusal)
		}
	}
}

func baseSingleQueryAuthState(orgID, membershipID, incarnation uuid.UUID) tenancy.AdminContextAuthorization {
	ownerID := 41
	return tenancy.AdminContextAuthorization{
		AccountFound: true, AccountEnabled: true, AccountIncarnationID: incarnation, PlatformAdmin: false,
		SessionActive: true, SessionPurpose: models.SessionPurposeAccount,
		OrganizationFound: true, OrganizationID: orgID, OrganizationStatus: tenancy.OrganizationActive,
		OrganizationOwnerID: &ownerID, OrganizationDefault: true, PolicyRevision: 9,
		MembershipFound: true, MembershipID: membershipID, MembershipOrganizationID: orgID,
		MembershipAccountID: 41, MembershipStatus: tenancy.MembershipActive,
		LegacyRole: "admin", SecurityRevision: 11,
	}
}

func TestAdminContextAuthorizeSingleQuerySuccessAndDecoupledPolicyRevision(t *testing.T) {
	orgID := uuid.MustParse("10000000-0000-0000-0000-000000000001")
	membershipID := uuid.MustParse("20000000-0000-0000-0000-000000000002")
	incarnation := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	claims := auth.AdminContextClaims{
		AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session",
		Scope: auth.AdminScopeOrganization, OrganizationID: orgID, MembershipID: membershipID,
		PolicyRevision: 7, SecurityRevision: 11, EffectiveAuthority: "organization_admin",
	}

	// Fallback stubs intentionally fail if called: single-query must collapse all 4 checks into 1.
	resolver := &adminContextResolverStub{err: errors.New("fallback resolver must not be called")}
	members := &adminContextMembershipStoreStub{err: errors.New("fallback membership must not be called")}
	platform := adminContextPlatformAuthorizerStub{err: errors.New("fallback platform must not be called")}
	authz := &stubAdminContextAuthorizer{state: baseSingleQueryAuthState(orgID, membershipID, incarnation)}

	mw := NewAdminContextMiddleware(auth.NewAdminContextTokenService("single-query-secret"), resolver, members, platform, failingSessionValidator{})
	mw.SetAuthorizer(authz)

	ctx, refusal := mw.Authorize(context.Background(), claims)
	if refusal != nil {
		t.Fatalf("Authorize() refused = %+v", refusal)
	}
	if authz.calls != 1 || authz.gotAccountID != 41 || authz.gotSessionID != "login-session" || authz.gotScope != "organization" || authz.gotOrgID != orgID {
		t.Fatalf("authorizer call = calls:%d acct:%d sess:%q scope:%q org:%s", authz.calls, authz.gotAccountID, authz.gotSessionID, authz.gotScope, authz.gotOrgID)
	}
	tenant, ok := tenancy.FromContext(ctx)
	if !ok || tenant.OrganizationID != orgID || tenant.MembershipID != membershipID || !tenant.OrganizationDefault || tenant.PolicyRevision != 9 || tenant.SecurityRevision != 11 {
		t.Fatalf("tenant = %+v, ok=%v", tenant, ok)
	}
}

func TestAdminContextAuthorizeSingleQueryEnforcesLiveInvariants(t *testing.T) {
	orgID := uuid.MustParse("10000000-0000-0000-0000-000000000001")
	membershipID := uuid.MustParse("20000000-0000-0000-0000-000000000002")
	incarnation := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	orgClaims := auth.AdminContextClaims{
		AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session",
		Scope: auth.AdminScopeOrganization, OrganizationID: orgID, MembershipID: membershipID,
		PolicyRevision: 7, SecurityRevision: 11, EffectiveAuthority: "organization_admin",
	}

	cases := map[string]struct {
		claims auth.AdminContextClaims
		mutate func(*tenancy.AdminContextAuthorization)
		err    error
		status int
		code   string
	}{
		"db unavailable":           {orgClaims, nil, errors.New("db down"), http.StatusServiceUnavailable, "tenant_unavailable"},
		"session inactive":         {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.SessionActive = false }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"remote playback session":  {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.SessionPurpose = models.SessionPurposeRemotePlayback }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"account disabled":         {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.AccountEnabled = false }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"incarnation mismatch":     {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.AccountIncarnationID = uuid.New() }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"org missing":              {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.OrganizationFound = false }, nil, http.StatusUnauthorized, "tenant_session_required"},
		"org suspended":            {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.OrganizationStatus = tenancy.OrganizationSuspended }, nil, http.StatusForbidden, "organization_suspended"},
		"org initializing":         {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.OrganizationStatus = tenancy.OrganizationInitializing }, nil, http.StatusUnauthorized, "tenant_session_required"},
		"membership suspended":     {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.MembershipStatus = tenancy.MembershipSuspended }, nil, http.StatusForbidden, "organization_suspended"},
		"membership invited":       {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.MembershipStatus = tenancy.MembershipInvited }, nil, http.StatusUnauthorized, "tenant_session_required"},
		"security revision moved":  {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.SecurityRevision = 12 }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"demoted org admin":        {orgClaims, func(s *tenancy.AdminContextAuthorization) { s.LegacyRole = "user" }, nil, http.StatusUnauthorized, "authorization_state_stale"},
		"platform admin lost":      {auth.AdminContextClaims{AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session", Scope: auth.AdminScopePlatform}, nil, nil, http.StatusForbidden, "insufficient_platform_authority"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			state := baseSingleQueryAuthState(orgID, membershipID, incarnation)
			if tc.mutate != nil {
				tc.mutate(&state)
			}
			mw := NewAdminContextMiddleware(auth.NewAdminContextTokenService("single-query-secret"), nil, nil, nil, fixedSessionValidator{valid: true})
			mw.SetAuthorizer(&stubAdminContextAuthorizer{state: state, err: tc.err})
			_, refusal := mw.Authorize(context.Background(), tc.claims)
			if refusal == nil || refusal.Status != tc.status || refusal.Code != tc.code {
				t.Fatalf("refusal = %+v, want %d %s", refusal, tc.status, tc.code)
			}
		})
	}
}

func TestAdminContextAuthorizeSingleQueryPlatformAndSupportBreakGlass(t *testing.T) {
	orgID := uuid.MustParse("10000000-0000-0000-0000-000000000001")
	membershipID := uuid.MustParse("20000000-0000-0000-0000-000000000002")
	incarnation := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	state := baseSingleQueryAuthState(orgID, membershipID, incarnation)
	state.PlatformAdmin = true

	authz := &stubAdminContextAuthorizer{state: state}
	support := &stubSupportValidator{policyRevision: 7}
	mw := NewAdminContextMiddleware(auth.NewAdminContextTokenService("single-query-secret"), nil, nil, nil, fixedSessionValidator{valid: true})
	mw.SetAuthorizer(authz)
	mw.SetSupportAccess(support)

	platformClaims := auth.AdminContextClaims{
		AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session", Scope: auth.AdminScopePlatform,
	}
	ctx, refusal := mw.Authorize(context.Background(), platformClaims)
	if refusal != nil {
		t.Fatalf("platform Authorize() refused = %+v", refusal)
	}
	if authz.gotOrgID != uuid.Nil {
		t.Fatalf("platform query orgID = %s, want nil", authz.gotOrgID)
	}
	if _, ok := tenancy.FromContext(ctx); ok {
		t.Fatal("platform pass should not attach tenancy.Context")
	}

	supportClaims := auth.AdminContextClaims{
		AccountID: 41, AccountIncarnationID: incarnation, SessionID: "login-session",
		Scope: auth.AdminScopeOrganization, OrganizationID: orgID, SupportAccessID: uuid.New(),
		PolicyRevision: 7, EffectiveAuthority: "platform_admin",
	}
	ctx, refusal = mw.Authorize(context.Background(), supportClaims)
	if refusal != nil || support.calls != 1 {
		t.Fatalf("support Authorize() refusal=%+v calls=%d", refusal, support.calls)
	}
	if tenant, ok := tenancy.FromContext(ctx); !ok || tenant.OrganizationID != orgID {
		t.Fatalf("support tenant = %+v, ok=%v", tenant, ok)
	}
}
