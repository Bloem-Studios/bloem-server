package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

const (
	// AdminContextCookieName is the HTTP cookie name cleared by HandleDelete
	// and optionally read by HandleRefresh when clients persist the
	// administrative context in a cookie.
	AdminContextCookieName = "bloem_admin_session"
	adminContextHeaderName = "X-Admin-Context-Token"
)

type adminContextSessionRequest struct {
	Scope          auth.AdminScope `json:"scope"`
	OrganizationID string          `json:"organization_id,omitempty"`
	// Support asks for break-glass access to an organization the caller is not
	// a member of. It is ignored when the caller has an active membership.
	Support *adminContextSupportRequest `json:"support,omitempty"`
}

// adminContextSupportRequest carries the reason for a new support access, or
// the id of an open one to renew the pass under.
type adminContextSupportRequest struct {
	Reason   string `json:"reason,omitempty"`
	AccessID string `json:"access_id,omitempty"`
}

type adminContextSessionResponse struct {
	AccessToken string              `json:"access_token"`
	ExpiresAt   time.Time           `json:"expires_at"`
	Context     adminContextSummary `json:"context"`
}

type adminContextSummary struct {
	Key              string          `json:"key"`
	Scope            auth.AdminScope `json:"scope"`
	OrganizationID   string          `json:"organization_id,omitempty"`
	MembershipID     string          `json:"membership_id,omitempty"`
	Name             string          `json:"name"`
	Status           string          `json:"status"`
	Authority        string          `json:"authority"`
	PolicyRevision   int64           `json:"policy_revision,omitempty"`
	SecurityRevision int64           `json:"security_revision,omitempty"`
	// AccessBasis says how the caller reaches the organization: as a member
	// ("membership") or under break-glass access ("support"). Absent for the
	// platform context.
	AccessBasis      string     `json:"access_basis,omitempty"`
	SupportAccessID  string     `json:"support_access_id,omitempty"`
	SupportExpiresAt *time.Time `json:"support_expires_at,omitempty"`
}

// AdminContextSessionStore reads the durable membership data used when a
// caller selects Organization scope. The ID is never accepted from the body.
type AdminContextSessionStore interface {
	GetMembership(context.Context, int, uuid.UUID) (tenancy.Membership, error)
	GetOrganization(context.Context, uuid.UUID) (tenancy.Organization, error)
}

type AdminContextSessionResolver interface {
	Resolve(context.Context, int, *uuid.UUID, bool) (tenancy.Context, error)
}

// AdminContextProfileStepUp decides whether the household profile a request
// declares (profileID, with its X-Profile-Token) may open an administrative
// context for the claims' account. It applies Silo's acting-admin rule
// without the admin-role check: the declared profile must be the account's
// primary profile, proven with its PIN token when it has a PIN, or the
// request declares no profile and no household profile is PIN-protected or
// limited. It returns access.ErrProfileUnverified when the primary profile's
// PIN proof is missing or invalid.
type AdminContextProfileStepUp func(ctx context.Context, claims *auth.Claims, profileID, profileToken string) (bool, error)

// AdminContextSessionHandler exchanges an authenticated account session for a
// separate short-lived administrative context token.
type AdminContextSessionHandler struct {
	tokens      auth.AdminContextTokenService
	resolver    AdminContextSessionResolver
	memberships AdminContextSessionStore
	platform    auth.PlatformAdminAuthorizer
	support     SupportAccessStore
	stepUp      AdminContextProfileStepUp
}

// SetProfileStepUp installs the acting-as-primary-profile decision every
// exchange and refresh must pass. Without one both refuse.
func (h *AdminContextSessionHandler) SetProfileStepUp(stepUp AdminContextProfileStepUp) {
	if h != nil {
		h.stepUp = stepUp
	}
}

// requireActingPrimary applies the profile step-up and writes the refusal.
func (h *AdminContextSessionHandler) requireActingPrimary(w http.ResponseWriter, r *http.Request, claims *auth.Claims) bool {
	if h.stepUp == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return false
	}
	allowed, err := h.stepUp(r.Context(), claims, strings.TrimSpace(r.Header.Get("X-Profile-Id")), r.Header.Get("X-Profile-Token"))
	switch {
	case errors.Is(err, access.ErrProfileUnverified):
		writeError(w, http.StatusForbidden, "profile_unverified", "Profile verification required")
		return false
	case err != nil:
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return false
	case !allowed:
		writeError(w, http.StatusForbidden, "forbidden", "Admin access requires the account's primary profile")
		return false
	}
	return true
}

func NewAdminContextSessionHandler(tokens auth.AdminContextTokenService, resolver AdminContextSessionResolver, memberships AdminContextSessionStore, platform auth.PlatformAdminAuthorizer) *AdminContextSessionHandler {
	return &AdminContextSessionHandler{tokens: tokens, resolver: resolver, memberships: memberships, platform: platform}
}

func (h *AdminContextSessionHandler) HandleSession(w http.ResponseWriter, r *http.Request) {
	claims, actorIncarnation, ok := validateAdminSessionClaims(w, r)
	if !ok {
		return
	}
	if h == nil || h.tokens == nil || h.resolver == nil || h.memberships == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	if !h.requireActingPrimary(w, r, claims) {
		return
	}

	var request adminContextSessionRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
		return
	}

	switch request.Scope {
	case auth.AdminScopePlatform:
		h.handlePlatformScope(w, r, claims, actorIncarnation, request)
	case auth.AdminScopeOrganization:
		h.handleOrganizationScope(w, r, claims, actorIncarnation, request)
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "Unknown administrative context scope")
	}
}

// HandleRefresh handles POST /api/bloem/v2/admin/session/refresh.
// It applies the same login-session, impersonation, and remote-playback guards
// as HandleSession, re-validates live platform/organization/membership
// eligibility, and mints a fresh administrative context token.
func (h *AdminContextSessionHandler) HandleRefresh(w http.ResponseWriter, r *http.Request) {
	claims, actorIncarnation, ok := validateAdminSessionClaims(w, r)
	if !ok {
		return
	}
	if h == nil || h.tokens == nil || h.resolver == nil || h.memberships == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	if !h.requireActingPrimary(w, r, claims) {
		return
	}
	request, ok := h.resolveRefreshRequest(w, r, claims, actorIncarnation)
	if !ok {
		return
	}
	if request.Support != nil && request.Support.AccessID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "Support session refresh requires an existing access_id")
		return
	}
	switch request.Scope {
	case auth.AdminScopePlatform:
		h.handlePlatformScope(w, r, claims, actorIncarnation, request)
	case auth.AdminScopeOrganization:
		h.handleOrganizationScope(w, r, claims, actorIncarnation, request)
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "Unknown administrative context scope")
	}
}

// HandleDelete handles DELETE /api/bloem/v2/admin/session.
// It applies the same login-session, impersonation, and remote-playback guards
// as HandleSession, clears any administrative session cookie, and returns 204.
func (h *AdminContextSessionHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := validateAdminSessionClaims(w, r); !ok {
		return
	}
	clearAdminContextCookie(w, r)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *AdminContextSessionHandler) resolveRefreshRequest(
	w http.ResponseWriter,
	r *http.Request,
	claims *auth.Claims,
	actorIncarnation uuid.UUID,
) (adminContextSessionRequest, bool) {
	if r.Body != nil {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
			return adminContextSessionRequest{}, false
		}
		if len(bytes.TrimSpace(body)) > 0 {
			var request adminContextSessionRequest
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&request); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
				return adminContextSessionRequest{}, false
			}
			if err := decoder.Decode(&struct{}{}); err != io.EOF {
				writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
				return adminContextSessionRequest{}, false
			}
			if request.Scope != "" {
				return request, true
			}
		}
	}

	existing, found, ok := h.extractExistingAdminContext(w, r)
	if !ok {
		return adminContextSessionRequest{}, false
	}
	if !found {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid administrative context request")
		return adminContextSessionRequest{}, false
	}
	if existing.AccountID != claims.UserID || existing.AccountIncarnationID != actorIncarnation || existing.SessionID != claims.SessionID {
		writeError(w, http.StatusUnauthorized, "authorization_state_stale", "Tenant authorization state is stale")
		return adminContextSessionRequest{}, false
	}
	request := adminContextSessionRequest{Scope: existing.Scope}
	if existing.Scope == auth.AdminScopeOrganization {
		request.OrganizationID = existing.OrganizationID.String()
		if existing.SupportAccessID != uuid.Nil {
			request.Support = &adminContextSupportRequest{AccessID: existing.SupportAccessID.String()}
		}
	}
	return request, true
}

func (h *AdminContextSessionHandler) extractExistingAdminContext(w http.ResponseWriter, r *http.Request) (auth.AdminContextClaims, bool, bool) {
	if existing, ok := middleware.GetAdminContextClaims(r.Context()); ok {
		return existing, true, true
	}
	raw := strings.TrimSpace(r.Header.Get(adminContextHeaderName))
	if parts := strings.Fields(raw); len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
		raw = parts[1]
	}
	if raw == "" {
		if cookie, err := r.Cookie(AdminContextCookieName); err == nil {
			raw = strings.TrimSpace(cookie.Value)
		}
	}
	if raw == "" {
		return auth.AdminContextClaims{}, false, true
	}
	parsed, err := h.tokens.Parse(raw)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "tenant_session_required", "Valid administrative context required")
		return auth.AdminContextClaims{}, false, false
	}
	return parsed, true, true
}

func clearAdminContextCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     AdminContextCookieName,
		Value:    "",
		Path:     "/api/bloem/v2/admin",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   r != nil && (r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")),
		SameSite: http.SameSiteLaxMode,
	})
}

// validateAdminSessionClaims verifies the caller presents its own account login
// session before exchanging it for an administrative context token.
// Impersonated and remote-playback sessions are refused so neither view-as nor
// device handoffs can escalate into admin contexts or bypass break-glass
// support access. The acting-as-primary-profile step-up runs after this
// (requireActingPrimary), on the exchange and on every refresh.
func validateAdminSessionClaims(w http.ResponseWriter, r *http.Request) (*auth.Claims, uuid.UUID, bool) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil || claims.UserID <= 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return nil, uuid.Nil, false
	}
	actorIncarnation, err := uuid.Parse(claims.AccountIncarnationID)
	if err != nil || actorIncarnation == uuid.Nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authenticated account identity is incomplete")
		return nil, uuid.Nil, false
	}
	// The context is bound to the login session it is exchanged from, so a
	// credential without one (an API key) cannot open a context that nothing
	// could later revoke.
	if claims.SessionID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Administrative context requires a login session")
		return nil, uuid.Nil, false
	}
	if claims.ImpersonatorUserID != nil {
		writeError(w, http.StatusForbidden, "impersonation_forbidden", "Impersonated sessions cannot open an administrative context")
		return nil, uuid.Nil, false
	}
	if claims.IsRemotePlayback() {
		writeError(w, http.StatusForbidden, "session_purpose_forbidden", "Remote playback sessions cannot open an administrative context")
		return nil, uuid.Nil, false
	}
	return claims, actorIncarnation, true
}

func (h *AdminContextSessionHandler) handlePlatformScope(w http.ResponseWriter, r *http.Request, claims *auth.Claims, actorIncarnation uuid.UUID, request adminContextSessionRequest) {
	if request.OrganizationID != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "Platform context cannot select an organization")
		return
	}
	platformAdmin, err := h.platformAdmin(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	if !platformAdmin {
		writeError(w, http.StatusForbidden, "insufficient_platform_authority", "Platform administrator authority required")
		return
	}
	h.mint(w, auth.AdminContextClaims{AccountID: claims.UserID, AccountIncarnationID: actorIncarnation, SessionID: claims.SessionID, Scope: auth.AdminScopePlatform}, adminContextSummary{
		Key: "platform", Scope: auth.AdminScopePlatform, Name: "Platform", Status: "active", Authority: "platform_admin",
	})
}

func (h *AdminContextSessionHandler) handleOrganizationScope(w http.ResponseWriter, r *http.Request, claims *auth.Claims, actorIncarnation uuid.UUID, request adminContextSessionRequest) {
	organizationID, err := uuid.Parse(request.OrganizationID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Organization context requires an organization_id")
		return
	}
	resolved, err := h.resolver.Resolve(r.Context(), claims.UserID, &organizationID, false)
	if err != nil {
		// A caller with no membership here may ask for break-glass access.
		// Anything else, and every caller that cannot, gets exactly the
		// answer it always got.
		if request.Support != nil && h.support != nil && errors.Is(err, tenancy.ErrTenantNotFoundOrHidden) {
			h.openSupport(w, r, claims, actorIncarnation, organizationID, *request.Support)
			return
		}
		writeAdminContextSessionResolveError(w, err)
		return
	}
	membership, err := h.memberships.GetMembership(r.Context(), claims.UserID, organizationID)
	if err != nil {
		writeAdminContextSessionMembershipError(w, err)
		return
	}
	if resolved.AccountID != claims.UserID || resolved.OrganizationID != organizationID || resolved.MembershipID != membership.ID ||
		resolved.PolicyRevision <= 0 || resolved.SecurityRevision <= 0 || membership.AccountID != claims.UserID ||
		membership.OrganizationID != organizationID || membership.Status != tenancy.MembershipActive {
		writeError(w, http.StatusUnauthorized, "authorization_state_stale", "Tenant authorization state is stale")
		return
	}
	organization, err := h.memberships.GetOrganization(r.Context(), organizationID)
	if err != nil || organization.ID != organizationID || organization.Status != tenancy.OrganizationActive {
		writeAdminContextSessionOrganizationError(w, err)
		return
	}
	authority := "organization_admin"
	platformAdmin, err := h.platformAdmin(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	if platformAdmin {
		authority = "platform_admin"
	} else if membership.LegacyRole != "admin" {
		writeError(w, http.StatusForbidden, "insufficient_organization_authority", "Organization administrator authority required")
		return
	}
	h.mint(w, auth.AdminContextClaims{
		AccountID: claims.UserID, AccountIncarnationID: actorIncarnation, SessionID: claims.SessionID, Scope: auth.AdminScopeOrganization,
		OrganizationID: organizationID, MembershipID: membership.ID,
		PolicyRevision: resolved.PolicyRevision, SecurityRevision: resolved.SecurityRevision,
		EffectiveAuthority: authority,
	}, adminContextSummary{
		Key: "organization:" + organizationID.String(), Scope: auth.AdminScopeOrganization,
		OrganizationID: organizationID.String(), MembershipID: membership.ID.String(), Name: organization.Name, Status: string(organization.Status), Authority: authority,
		PolicyRevision: resolved.PolicyRevision, SecurityRevision: resolved.SecurityRevision,
		AccessBasis: "membership",
	})
}

func (h *AdminContextSessionHandler) platformAdmin(ctx context.Context, accountID int) (bool, error) {
	if h == nil || h.platform == nil {
		return false, tenancy.ErrTenantUnavailable
	}
	return h.platform.IsPlatformAdmin(ctx, accountID)
}

func (h *AdminContextSessionHandler) mint(w http.ResponseWriter, claims auth.AdminContextClaims, summary adminContextSummary) {
	token, err := h.tokens.Mint(claims)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	parsed, err := h.tokens.Parse(token)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, adminContextSessionResponse{AccessToken: token, ExpiresAt: parsed.ExpiresAt, Context: summary})
}

func writeAdminContextSessionResolveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenancy.ErrTenantSuspended):
		writeError(w, http.StatusForbidden, "organization_suspended", "Tenant access is suspended")
	case errors.Is(err, tenancy.ErrTenantNotFoundOrHidden), errors.Is(err, tenancy.ErrOwnershipResolutionRequired):
		writeError(w, http.StatusNotFound, "not_found", "Organization not found")
	default:
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
	}
}

func writeAdminContextSessionMembershipError(w http.ResponseWriter, err error) {
	if errors.Is(err, tenancy.ErrMembershipNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Organization not found")
		return
	}
	writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
}

func writeAdminContextSessionOrganizationError(w http.ResponseWriter, err error) {
	if errors.Is(err, tenancy.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Organization not found")
		return
	}
	writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant authorization is unavailable")
}
