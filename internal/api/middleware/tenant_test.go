package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type tenantResolverStub struct {
	gotAccountID      int
	gotOrganizationID *uuid.UUID
	gotLegacy         bool
	result            tenancy.Context
	err               error
}

func (s *tenantResolverStub) Resolve(_ context.Context, accountID int, organizationID *uuid.UUID, legacy bool) (tenancy.Context, error) {
	s.gotAccountID = accountID
	s.gotOrganizationID = organizationID
	s.gotLegacy = legacy
	return s.result, s.err
}

func runTenantMiddleware(t *testing.T, middleware func(http.Handler) http.Handler, claims *auth.Claims, headers map[string]string) (int, tenancy.Context, bool, *auth.Claims) {
	t.Helper()
	var gotTenant tenancy.Context
	var gotTenantOK bool
	var gotClaims *auth.Claims
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenant, gotTenantOK = tenancy.FromContext(r.Context())
		gotClaims = GetClaims(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/organizations", nil)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if claims != nil {
		req = req.WithContext(SetClaims(req.Context(), claims))
	}
	rec := httptest.NewRecorder()
	middleware(next).ServeHTTP(rec, req)
	return rec.Code, gotTenant, gotTenantOK, gotClaims
}

func TestTenantResolveLegacyRejectsSuspendedMembership(t *testing.T) {
	middleware := NewTenantMiddleware(&tenantResolverStub{err: tenancy.ErrTenantSuspended})
	status, _, ok, _ := runTenantMiddleware(t, middleware.ResolveLegacy, &auth.Claims{UserID: 41}, nil)
	if status != http.StatusForbidden || ok {
		t.Fatalf("status/context = %d/%v, want 403/false", status, ok)
	}
}

func TestTenantResolveLegacyTokenUsesDefaultAndPreservesClaims(t *testing.T) {
	want := tenancy.Context{OrganizationID: uuid.New(), MembershipID: uuid.New(), AccountID: 41, PolicyRevision: 7, SecurityRevision: 11, Legacy: true}
	resolver := &tenantResolverStub{result: want}
	middleware := NewTenantMiddleware(resolver)
	claims := &auth.Claims{UserID: 41, Role: "custom-operator", ProfileID: "profile-7"}

	status, got, ok, gotClaims := runTenantMiddleware(t, middleware.ResolveLegacy, claims, map[string]string{
		"X-Organization-Id": uuid.NewString(),
	})
	if status != http.StatusNoContent || !ok || got != want {
		t.Fatalf("status/context = %d, %#v, %v; want 204, %#v, true", status, got, ok, want)
	}
	if resolver.gotOrganizationID != nil || !resolver.gotLegacy {
		t.Fatalf("legacy resolver accepted caller organization: organization=%v legacy=%v", resolver.gotOrganizationID, resolver.gotLegacy)
	}
	if gotClaims != claims || gotClaims.Role != "custom-operator" || gotClaims.ProfileID != "profile-7" {
		t.Fatalf("legacy claims changed: %#v", gotClaims)
	}
}

func TestTenantResolveLegacyRejectsResolverFailure(t *testing.T) {
	middleware := NewTenantMiddleware(&tenantResolverStub{err: errors.New("database unavailable")})
	status, _, ok, _ := runTenantMiddleware(t, middleware.ResolveLegacy, &auth.Claims{UserID: 41}, nil)
	if status != http.StatusServiceUnavailable || ok {
		t.Fatalf("status/context = %d/%v, want 503/false", status, ok)
	}
}

// TestTenantResolveNativeProjectsIntoTheDefaultOrganization: no token selects
// an organization of its own, so a native request is the account's default
// organization, whatever the caller sends.
func TestTenantResolveNativeProjectsIntoTheDefaultOrganization(t *testing.T) {
	want := tenancy.Context{OrganizationID: uuid.New(), MembershipID: uuid.New(), AccountID: 41, PolicyRevision: 7, SecurityRevision: 11, Legacy: true}
	resolver := &tenantResolverStub{result: want}
	middleware := NewTenantMiddleware(resolver)
	status, got, ok, _ := runTenantMiddleware(t, middleware.ResolveNative, &auth.Claims{UserID: 41}, map[string]string{
		"X-Organization-Id": uuid.NewString(),
	})
	if status != http.StatusNoContent || !ok || got != want || !resolver.gotLegacy || resolver.gotOrganizationID != nil {
		t.Fatalf("native request not projected into the default organization: %d %#v legacy=%v organization=%v", status, got, resolver.gotLegacy, resolver.gotOrganizationID)
	}
}

// Bloem's own routes keep the tenant gate's JSON body; only the v2 gate chain
// translates the refusal (by the recorded reason) into Silo's problem.
func TestTenantResolverFailureKeepsBloemBody(t *testing.T) {
	middleware := NewTenantMiddleware(&tenantResolverStub{err: errors.New("database unavailable")})
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/organizations", nil)
	req = req.WithContext(SetClaims(req.Context(), &auth.Claims{UserID: 41}))
	rec := httptest.NewRecorder()
	middleware.ResolveLegacy(http.NotFoundHandler()).ServeHTTP(rec, req)
	if want := `{"error":"tenant_unavailable","message":"Tenant authorization is unavailable"}` + "\n"; rec.Code != http.StatusServiceUnavailable || rec.Body.String() != want {
		t.Fatalf("got %d %q, want 503 %q", rec.Code, rec.Body.String(), want)
	}
	recorder := &reasonRecorder{ResponseWriter: httptest.NewRecorder()}
	middleware.ResolveLegacy(http.NotFoundHandler()).ServeHTTP(recorder, req)
	if recorder.reason != ReasonTenantUnavailable {
		t.Fatalf("recorded reason %q, want %q", recorder.reason, ReasonTenantUnavailable)
	}
}

type reasonRecorder struct {
	http.ResponseWriter
	reason string
}

func (r *reasonRecorder) RecordDenialReason(reason string) { r.reason = reason }

type middlewareOrgMembershipStub struct {
	org        tenancy.Organization
	membership tenancy.Membership
	err        error
}

func (s middlewareOrgMembershipStub) OrganizationMembership(_ context.Context, _ int, organizationID *uuid.UUID) (tenancy.Organization, tenancy.Membership, error) {
	if s.err != nil {
		return s.org, tenancy.Membership{}, s.err
	}
	if organizationID != nil && *organizationID != s.org.ID {
		return tenancy.Organization{}, tenancy.Membership{}, tenancy.ErrOrganizationNotFound
	}
	return s.org, s.membership, nil
}

func TestTenantMiddlewareResolvesNonDefaultOrganization(t *testing.T) {
	ownerID := 1
	orgID := uuid.New()
	membershipID := uuid.New()
	baseOrg := tenancy.Organization{
		ID:             orgID,
		Status:         tenancy.OrganizationActive,
		OwnerAccountID: &ownerID,
		PolicyRevision: 3,
		Default:        false,
	}
	baseMembership := tenancy.Membership{
		ID:               membershipID,
		OrganizationID:   orgID,
		AccountID:        41,
		Status:           tenancy.MembershipActive,
		SecurityRevision: 5,
	}

	t.Run("active non-default org resolves on legacy and native routes", func(t *testing.T) {
		mw := NewTenantMiddleware(tenancy.NewResolver(middlewareOrgMembershipStub{
			org:        baseOrg,
			membership: baseMembership,
		}))
		for name, wrap := range map[string]func(http.Handler) http.Handler{
			"legacy": mw.ResolveLegacy,
			"native": mw.ResolveNative,
		} {
			status, got, ok, _ := runTenantMiddleware(t, wrap, &auth.Claims{UserID: 41}, map[string]string{
				"X-Organization-Id": uuid.NewString(),
			})
			if status != http.StatusNoContent || !ok {
				t.Fatalf("%s: status/ok = %d/%v, want 204/true", name, status, ok)
			}
			if got.OrganizationID != orgID || got.MembershipID != membershipID || got.OrganizationDefault || !got.Legacy {
				t.Fatalf("%s: tenant = %#v, want non-default legacy context", name, got)
			}
		}
	})

	for _, tc := range []struct {
		name             string
		mutateOrg        func(*tenancy.Organization)
		mutateMembership func(*tenancy.Membership)
		wantStatus       int
	}{
		{
			name:             "suspended membership in non-default org returns 403",
			mutateMembership: func(m *tenancy.Membership) { m.Status = tenancy.MembershipSuspended },
			wantStatus:       http.StatusForbidden,
		},
		{
			name:       "suspended non-default org returns 403",
			mutateOrg:  func(o *tenancy.Organization) { o.Status = tenancy.OrganizationSuspended },
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "initializing non-default org returns 401",
			mutateOrg:  func(o *tenancy.Organization) { o.Status = tenancy.OrganizationInitializing },
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "initializing default org still returns 204",
			mutateOrg:  func(o *tenancy.Organization) { o.Default = true; o.Status = tenancy.OrganizationInitializing },
			wantStatus: http.StatusNoContent,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			org := baseOrg
			if tc.mutateOrg != nil {
				tc.mutateOrg(&org)
			}
			membership := baseMembership
			if tc.mutateMembership != nil {
				tc.mutateMembership(&membership)
			}
			mw := NewTenantMiddleware(tenancy.NewResolver(middlewareOrgMembershipStub{
				org:        org,
				membership: membership,
			}))
			status, _, ok, _ := runTenantMiddleware(t, mw.ResolveNative, &auth.Claims{UserID: 41}, nil)
			if status != tc.wantStatus || ok != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status/ok = %d/%v, want %d/%v", status, ok, tc.wantStatus, tc.wantStatus == http.StatusNoContent)
			}
		})
	}
}
