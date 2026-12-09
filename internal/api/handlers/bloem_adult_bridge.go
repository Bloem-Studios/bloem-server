package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/adultbridge"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/auth/passwordhash"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/permissioncatalog"
	"github.com/Silo-Server/silo-server/internal/ratelimit"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

const (
	adultBridgeBodyLimit = 16 << 10
	// headerAdultBridgeSecret is the HTTP header carrying the shared bridge secret.
	headerAdultBridgeSecret = "X-Bloem-Adult-Bridge-Secret" //nolint:gosec // HTTP header name, not a credential

	adultReasonInteractiveRequired = "interactive_session_required"
	adultReasonProfileRequired     = "profile_required"
	adultReasonAccountDisabled     = "account_disabled"
	adultReasonProfileNotFound     = "profile_not_found"
	adultReasonOrgMismatch         = "organization_mismatch"
	adultReasonRevoked             = "session_revoked"
	adultReasonEvaluationError     = "evaluation_error"
)

// BloemAdultBridgeUserLoader loads an account by ID.
type BloemAdultBridgeUserLoader interface {
	GetByID(ctx context.Context, id int) (*models.User, error)
}

// BloemAdultBridgeProfileLoader loads a single profile belonging to an account.
type BloemAdultBridgeProfileLoader interface {
	GetProfile(ctx context.Context, userID int, profileID string) (*userstore.Profile, error)
}

// BloemAdultBridgePolicyResolver resolves effective Tier 3 account/profile policy.
type BloemAdultBridgePolicyResolver interface {
	ResolvePolicy(ctx context.Context, user *models.User, profileID string, orgID uuid.UUID) (access.EffectiveUserPolicy, error)
}

// BloemAdultBridgePINVerifier compares an interactive PIN against a profile's hash.
type BloemAdultBridgePINVerifier interface {
	VerifyPIN(ctx context.Context, userID int, profile *userstore.Profile, pin string) (bool, error)
}

// BloemAdultBridgeOrgChecker verifies that an organization exists.
type BloemAdultBridgeOrgChecker interface {
	OrganizationExists(ctx context.Context, orgID uuid.UUID) (bool, error)
}

// BloemAdultBridgeTenantStanding re-validates the subject's organization and
// membership standing (tenancy.Resolver.ResolveProfile): an error means Bloem
// refuses the account in that organization, for example because the
// organization or the membership is suspended.
type BloemAdultBridgeTenantStanding interface {
	ResolveProfile(ctx context.Context, accountID int, organizationID uuid.UUID) (tenancy.Context, error)
}

// BloemAdultBridgeTicketStore issues and consumes single-use SSO launch tickets.
type BloemAdultBridgeTicketStore interface {
	Issue(ticket adultbridge.LaunchTicket) (string, error)
	Consume(token string) (adultbridge.LaunchTicket, bool)
}

// BloemAdultBridgeDeps collects dependencies for BloemAdultBridgeHandler.
type BloemAdultBridgeDeps struct {
	Config        adultbridge.Config
	Store         adultbridge.Store
	Tickets       BloemAdultBridgeTicketStore
	Users         BloemAdultBridgeUserLoader
	Profiles      BloemAdultBridgeProfileLoader
	Policy        BloemAdultBridgePolicyResolver
	ProfileTokens access.ProfileTokenValidator
	PINVerifier   BloemAdultBridgePINVerifier
	PINAttempts   *ratelimit.AttemptLimiter
	Organizations BloemAdultBridgeOrgChecker
	Tenants       BloemAdultBridgeTenantStanding
}

// BloemAdultBridgeHandler serves Bloem's federated adult bridge HTTP endpoints.
type BloemAdultBridgeHandler struct {
	cfg           adultbridge.Config
	store         adultbridge.Store
	tickets       BloemAdultBridgeTicketStore
	users         BloemAdultBridgeUserLoader
	profiles      BloemAdultBridgeProfileLoader
	policy        BloemAdultBridgePolicyResolver
	profileTokens access.ProfileTokenValidator
	pinVerifier   BloemAdultBridgePINVerifier
	pinAttempts   *ratelimit.AttemptLimiter
	organizations BloemAdultBridgeOrgChecker
	tenants       BloemAdultBridgeTenantStanding
}

// NewBloemAdultBridgeHandler constructs a BloemAdultBridgeHandler with fail-closed defaults.
func NewBloemAdultBridgeHandler(deps BloemAdultBridgeDeps) *BloemAdultBridgeHandler {
	tickets := deps.Tickets
	if tickets == nil {
		tickets = adultbridge.NewMemoryTicketStore(deps.Config.EffectiveTicketTTL(), nil)
	}
	pinVerifier := deps.PINVerifier
	if pinVerifier == nil {
		pinVerifier = defaultAdultPINVerifier{}
	}
	return &BloemAdultBridgeHandler{
		cfg:           deps.Config,
		store:         deps.Store,
		tickets:       tickets,
		users:         deps.Users,
		profiles:      deps.Profiles,
		policy:        deps.Policy,
		profileTokens: deps.ProfileTokens,
		pinVerifier:   pinVerifier,
		pinAttempts:   deps.PINAttempts,
		organizations: deps.Organizations,
		tenants:       deps.Tenants,
	}
}

// --- Exported JSON wire structs ---

// BloemAdultCapabilityResponse reports whether adult bridge access is available
// and enabled for the caller's active profile without exposing internal URLs or secrets.
type BloemAdultCapabilityResponse struct {
	Available     bool   `json:"available"`
	Enabled       bool   `json:"enabled"`
	OptedIn       bool   `json:"opted_in"`
	PinConfigured bool   `json:"pin_configured"`
	PinRequired   bool   `json:"pin_required"`
	Reason        string `json:"reason,omitempty"`
}

// BloemAdultProfileAccessRequest updates Tier 4 profile opt-in and age confirmation.
type BloemAdultProfileAccessRequest struct {
	OptedIn    *bool `json:"opted_in"`
	ConfirmAge bool  `json:"confirm_age,omitempty"`
}

// BloemAdultProfileAccessResponse returns the updated Tier 4 profile adult access state.
type BloemAdultProfileAccessResponse struct {
	OptedIn        bool       `json:"opted_in"`
	AgeConfirmed   bool       `json:"age_confirmed"`
	AgeConfirmedAt *time.Time `json:"age_confirmed_at,omitempty"`
	UnlockedRev    int64      `json:"unlocked_rev"`
}

// BloemAdultLaunchRequest optionally carries an interactive profile PIN for launch.
type BloemAdultLaunchRequest struct {
	PIN string `json:"pin,omitempty"`
}

// BloemAdultLaunchResponse carries the short-lived fragment-based SSO launch URL.
type BloemAdultLaunchResponse struct {
	LaunchURL string    `json:"launch_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// BloemAdultInternalExchangeRequest exchanges a single-use launch ticket from the sidecar.
type BloemAdultInternalExchangeRequest struct {
	Ticket string `json:"ticket"`
}

// BloemAdultInternalExchangeResponse returns verified identity claims after ticket exchange.
type BloemAdultInternalExchangeResponse struct {
	OrganizationID string    `json:"organization_id"`
	UserID         int       `json:"user_id"`
	ProfileID      string    `json:"profile_id"`
	DisplayName    string    `json:"display_name,omitempty"`
	UnlockedRev    int64     `json:"unlocked_rev"`
	IssuedAt       time.Time `json:"issued_at"`
}

// BloemAdultInternalIntrospectRequest asks Bloem to re-evaluate a live sidecar session.
type BloemAdultInternalIntrospectRequest struct {
	OrganizationID string `json:"organization_id"`
	UserID         int    `json:"user_id"`
	ProfileID      string `json:"profile_id"`
	UnlockedRev    int64  `json:"unlocked_rev"`
}

// BloemAdultInternalIntrospectResponse reports whether a sidecar session remains active.
type BloemAdultInternalIntrospectResponse struct {
	Active bool   `json:"active"`
	Reason string `json:"reason,omitempty"`
}

// BloemAdultInternalRevokeRequest revokes adult sessions for a profile ("Lock & Return to Bloem").
type BloemAdultInternalRevokeRequest struct {
	UserID    int    `json:"user_id"`
	ProfileID string `json:"profile_id"`
}

// BloemAdultInternalRevokeResponse confirms revocation with the new unlocked_rev.
type BloemAdultInternalRevokeResponse struct {
	Revoked     bool  `json:"revoked"`
	UnlockedRev int64 `json:"unlocked_rev"`
}

// BloemAdultOrgEntitlementRequest sets an organization's Tier 2 adult entitlement.
type BloemAdultOrgEntitlementRequest struct {
	Enabled *bool `json:"enabled"`
}

// BloemAdultOrgEntitlementResponse represents an organization's Tier 2 adult entitlement.
type BloemAdultOrgEntitlementResponse struct {
	OrganizationID  string     `json:"organization_id"`
	Enabled         bool       `json:"enabled"`
	UpdatedByUserID *int       `json:"updated_by_user_id,omitempty"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}

// --- Adapters ---

type userStoreProfileLoader struct {
	provider userstore.UserStoreProvider
}

// NewUserStoreProfileLoader adapts a userstore.UserStoreProvider to BloemAdultBridgeProfileLoader.
func NewUserStoreProfileLoader(provider userstore.UserStoreProvider) BloemAdultBridgeProfileLoader {
	return userStoreProfileLoader{provider: provider}
}

func (l userStoreProfileLoader) GetProfile(ctx context.Context, userID int, profileID string) (*userstore.Profile, error) {
	if l.provider == nil {
		return nil, adultbridge.ErrStoreUnavailable
	}
	store, err := l.provider.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return store.GetProfile(ctx, profileID)
}

type groupPolicyAdultResolver struct {
	provider access.GroupPolicyProvider
}

// NewGroupPolicyAdultResolver adapts an access.GroupPolicyProvider to BloemAdultBridgePolicyResolver.
func NewGroupPolicyAdultResolver(provider access.GroupPolicyProvider) BloemAdultBridgePolicyResolver {
	return groupPolicyAdultResolver{provider: provider}
}

func (r groupPolicyAdultResolver) ResolvePolicy(ctx context.Context, user *models.User, profileID string, orgID uuid.UUID) (access.EffectiveUserPolicy, error) {
	if user == nil {
		return access.EffectiveUserPolicy{}, nil
	}
	if r.provider == nil {
		return access.ApplyGroupPolicy(user, nil), nil
	}
	subject := access.GroupSubject{OrganizationID: orgID, AccountID: user.ID, ProfileID: profileID}
	return access.EffectivePolicyForSubject(ctx, user, subject, r.provider)
}

type defaultAdultPINVerifier struct{}

func (defaultAdultPINVerifier) VerifyPIN(ctx context.Context, _ int, profile *userstore.Profile, pin string) (bool, error) {
	if profile == nil || profile.PINHash == "" || pin == "" {
		return false, nil
	}
	permit, err := passwordhash.AdmitAhead(ctx)
	if err != nil {
		return false, err
	}
	defer permit.Release()
	return permit.Matches([]byte(profile.PINHash), []byte(pin))
}

// --- Viewer endpoints ---

// HandleCapability serves GET /api/bloem/v2/adult/capability.
func (h *BloemAdultBridgeHandler) HandleCapability(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	claims := apimw.GetClaims(r.Context())
	if claims == nil || claims.UserID <= 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	if !h.cfg.Enabled() {
		writeJSON(w, http.StatusOK, BloemAdultCapabilityResponse{
			PinRequired: true,
			Reason:      adultbridge.DenyPlatformDisabled,
		})
		return
	}
	if !isInteractiveLoginSession(claims) {
		writeJSON(w, http.StatusOK, BloemAdultCapabilityResponse{
			PinRequired: true,
			Reason:      adultReasonInteractiveRequired,
		})
		return
	}
	profileID := activeProfileID(r)
	if profileID == "" {
		writeJSON(w, http.StatusOK, BloemAdultCapabilityResponse{
			PinRequired: true,
			Reason:      adultReasonProfileRequired,
		})
		return
	}

	state, reason := h.loadViewerState(r.Context(), claims.UserID, profileID)
	if reason != "" {
		writeJSON(w, http.StatusOK, BloemAdultCapabilityResponse{
			PinRequired: true,
			Reason:      reason,
		})
		return
	}

	decision := adultbridge.EvaluateAccess(state.accessInput(true))
	writeJSON(w, http.StatusOK, buildCapabilityResponse(state, decision))
}

// HandleUpdateProfileAccess serves PUT /api/bloem/v2/adult/profile-access.
func (h *BloemAdultBridgeHandler) HandleUpdateProfileAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, profileID, ok := h.requireInteractiveViewer(w, r)
	if !ok {
		return
	}
	var req BloemAdultProfileAccessRequest
	if !decodeStrictJSON(w, r, &req, false) {
		return
	}
	if req.OptedIn == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "opted_in is required")
		return
	}
	if h == nil || h.store == nil || h.profiles == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Adult bridge is unavailable")
		return
	}

	if !*req.OptedIn {
		h.handleOptOutProfileAccess(w, r, claims, profileID, req.ConfirmAge)
		return
	}
	h.handleOptInProfileAccess(w, r, claims, profileID, req.ConfirmAge)
}

func (h *BloemAdultBridgeHandler) handleOptOutProfileAccess(
	w http.ResponseWriter,
	r *http.Request,
	claims *auth.Claims,
	profileID string,
	confirmAge bool,
) {
	profile, err := h.profiles.GetProfile(r.Context(), claims.UserID, profileID)
	if err != nil || profile == nil {
		writeError(w, http.StatusNotFound, "not_found", "Profile not found")
		return
	}
	if profile.PINHash != "" && !h.hasInteractiveProfileProof(r, claims, profile) {
		writeError(w, http.StatusForbidden, adultbridge.DenyPINVerificationRequired, "Interactive profile PIN verification required")
		return
	}
	updated, err := h.store.UpsertProfileAccess(r.Context(), claims.UserID, profileID, false, confirmAge)
	if err != nil {
		h.writeProfileStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileAccessResponse(updated))
}

func (h *BloemAdultBridgeHandler) handleOptInProfileAccess(
	w http.ResponseWriter,
	r *http.Request,
	claims *auth.Claims,
	profileID string,
	confirmAge bool,
) {
	if !h.cfg.Enabled() {
		writeError(w, http.StatusForbidden, adultbridge.DenyPlatformDisabled, "Adult bridge is not enabled")
		return
	}
	state, reason := h.loadViewerState(r.Context(), claims.UserID, profileID)
	if reason != "" {
		writeError(w, http.StatusForbidden, reason, "Adult access is not available for this profile")
		return
	}

	pinVerified := h.hasInteractiveProfileProof(r, claims, state.profile)
	in := state.accessInput(pinVerified)
	in.ProfileOptedIn = true
	in.AgeConfirmed = confirmAge || state.profileAccess.AgeConfirmed()

	if decision := adultbridge.EvaluateAccess(in); !decision.Allowed {
		writeError(w, http.StatusForbidden, decision.DenyReason, "Adult access opt-in denied")
		return
	}

	updated, err := h.store.UpsertProfileAccess(r.Context(), claims.UserID, profileID, true, confirmAge)
	if err != nil {
		h.writeProfileStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileAccessResponse(updated))
}

// HandleLaunch serves POST /api/bloem/v2/adult/launch.
func (h *BloemAdultBridgeHandler) HandleLaunch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, profileID, ok := h.requireInteractiveViewer(w, r)
	if !ok {
		return
	}
	var req BloemAdultLaunchRequest
	if !decodeStrictJSON(w, r, &req, true) {
		return
	}
	if !h.cfg.Enabled() {
		writeError(w, http.StatusForbidden, adultbridge.DenyPlatformDisabled, "Adult bridge is not enabled")
		return
	}
	if h == nil || h.tickets == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Adult bridge is unavailable")
		return
	}

	state, reason := h.loadViewerState(r.Context(), claims.UserID, profileID)
	if reason != "" {
		writeError(w, http.StatusForbidden, reason, "Adult bridge launch denied")
		return
	}

	pinVerified, err := h.verifyLaunchPIN(r, claims, state.profile, req.PIN)
	if err != nil {
		if apiErr, isAPI := errors.AsType[*APIError](err); isAPI {
			if apiErr.RetryAfter > 0 {
				w.Header().Set("Retry-After", formatRetryAfter(apiErr.RetryAfter))
			}
			writeError(w, apiErr.Status, apiErr.Code, apiErr.Message)
			return
		}
		writeError(w, http.StatusServiceUnavailable, "unavailable", "PIN verification is temporarily unavailable")
		return
	}

	decision := adultbridge.EvaluateAccess(state.accessInput(pinVerified))
	if !decision.Allowed {
		writeError(w, http.StatusForbidden, decision.DenyReason, "Adult bridge launch denied")
		return
	}

	h.issueLaunchTicket(w, r, state)
}

func (h *BloemAdultBridgeHandler) issueLaunchTicket(w http.ResponseWriter, r *http.Request, state viewerAdultState) {
	token, err := h.tickets.Issue(adultbridge.LaunchTicket{
		OrganizationID: state.orgID.String(),
		AccountID:      state.user.ID,
		ProfileID:      state.profile.ID,
		DisplayName:    state.profile.Name,
		UnlockedRev:    state.profileAccess.UnlockedRev,
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "issuing adult bridge launch ticket", "component", "api", "error", err)
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Unable to issue launch ticket")
		return
	}
	launchURL, err := adultbridge.BuildLaunchURL(h.cfg.PublicOrigin, token)
	if err != nil {
		slog.ErrorContext(r.Context(), "building adult bridge launch URL", "component", "api", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to build launch URL")
		return
	}
	writeJSON(w, http.StatusOK, BloemAdultLaunchResponse{
		LaunchURL: launchURL,
		ExpiresAt: time.Now().UTC().Add(h.cfg.EffectiveTicketTTL()),
	})
}

// --- Internal sidecar endpoints ---

// HandleInternalExchange serves POST /api/bloem/v2/adult/internal/exchange.
func (h *BloemAdultBridgeHandler) HandleInternalExchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !h.requireBridgeSecret(w, r) {
		return
	}
	var req BloemAdultInternalExchangeRequest
	if !decodeStrictJSON(w, r, &req, false) {
		return
	}
	ticketToken := strings.TrimSpace(req.Ticket)
	if ticketToken == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "ticket is required")
		return
	}
	if h.tickets == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Adult bridge is unavailable")
		return
	}

	ticket, ok := h.tickets.Consume(ticketToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid_ticket", "Launch ticket is invalid or expired")
		return
	}

	orgID, err := uuid.Parse(ticket.OrganizationID)
	if err != nil || orgID == uuid.Nil {
		writeError(w, http.StatusUnauthorized, "invalid_ticket", "Launch ticket is invalid")
		return
	}
	if active, reason := h.evaluateLiveSubject(r.Context(), orgID, ticket.AccountID, ticket.ProfileID, ticket.UnlockedRev); !active {
		writeError(w, http.StatusForbidden, reason, "Launch ticket is no longer authorized")
		return
	}

	writeJSON(w, http.StatusOK, BloemAdultInternalExchangeResponse{
		OrganizationID: ticket.OrganizationID,
		UserID:         ticket.AccountID,
		ProfileID:      ticket.ProfileID,
		DisplayName:    ticket.DisplayName,
		UnlockedRev:    ticket.UnlockedRev,
		IssuedAt:       ticket.IssuedAt,
	})
}

// HandleInternalIntrospect serves POST /api/bloem/v2/adult/internal/introspect.
func (h *BloemAdultBridgeHandler) HandleInternalIntrospect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !h.requireBridgeSecret(w, r) {
		return
	}
	var req BloemAdultInternalIntrospectRequest
	if !decodeStrictJSON(w, r, &req, false) {
		return
	}
	orgID, err := uuid.Parse(strings.TrimSpace(req.OrganizationID))
	if err != nil || orgID == uuid.Nil || req.UserID <= 0 || strings.TrimSpace(req.ProfileID) == "" || req.UnlockedRev <= 0 {
		writeJSON(w, http.StatusOK, BloemAdultInternalIntrospectResponse{
			Active: false,
			Reason: adultReasonEvaluationError,
		})
		return
	}

	active, reason := h.evaluateLiveSubject(r.Context(), orgID, req.UserID, strings.TrimSpace(req.ProfileID), req.UnlockedRev)
	writeJSON(w, http.StatusOK, BloemAdultInternalIntrospectResponse{
		Active: active,
		Reason: reason,
	})
}

// HandleInternalRevoke serves POST /api/bloem/v2/adult/internal/revoke.
func (h *BloemAdultBridgeHandler) HandleInternalRevoke(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !h.requireBridgeSecret(w, r) {
		return
	}
	var req BloemAdultInternalRevokeRequest
	if !decodeStrictJSON(w, r, &req, false) {
		return
	}
	profileID := strings.TrimSpace(req.ProfileID)
	if req.UserID <= 0 || profileID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "user_id and profile_id are required")
		return
	}
	if h.store == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Adult bridge is unavailable")
		return
	}

	rev, err := h.store.BumpProfileUnlockedRev(r.Context(), req.UserID, profileID)
	if err != nil {
		h.writeProfileStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, BloemAdultInternalRevokeResponse{
		Revoked:     true,
		UnlockedRev: rev,
	})
}

// --- Platform admin endpoints ---

// HandleGetOrgEntitlement serves GET /api/bloem/v2/admin/platform/organizations/{organization_id}/adult-entitlement.
func (h *BloemAdultBridgeHandler) HandleGetOrgEntitlement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := h.requirePlatformAdmin(w, r); !ok {
		return
	}
	orgID, ok := h.resolveAdminOrganization(w, r)
	if !ok {
		return
	}
	ent, err := h.store.GetOrganizationEntitlement(r.Context(), orgID)
	if err != nil {
		slog.ErrorContext(r.Context(), "reading adult organization entitlement", "component", "api", "organization_id", orgID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to read adult entitlement")
		return
	}
	writeJSON(w, http.StatusOK, toOrgEntitlementResponse(ent))
}

// HandleSetOrgEntitlement serves PUT /api/bloem/v2/admin/platform/organizations/{organization_id}/adult-entitlement.
func (h *BloemAdultBridgeHandler) HandleSetOrgEntitlement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := h.requirePlatformAdmin(w, r)
	if !ok {
		return
	}
	orgID, ok := h.resolveAdminOrganization(w, r)
	if !ok {
		return
	}
	var req BloemAdultOrgEntitlementRequest
	if !decodeStrictJSON(w, r, &req, false) {
		return
	}
	if req.Enabled == nil {
		writeAdminValidation(w, map[string]string{"enabled": "is required"})
		return
	}

	ent, err := h.store.SetOrganizationEntitlement(r.Context(), orgID, *req.Enabled, claims.AccountID)
	if errors.Is(err, adultbridge.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "storing adult organization entitlement", "component", "api", "organization_id", orgID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to store adult entitlement")
		return
	}
	writeJSON(w, http.StatusOK, toOrgEntitlementResponse(ent))
}

// --- Internal evaluation & helpers ---

type viewerAdultState struct {
	orgID         uuid.UUID
	user          *models.User
	profile       *userstore.Profile
	policy        access.EffectiveUserPolicy
	orgEntitled   bool
	profileAccess adultbridge.ProfileAccess
}

func (s viewerAdultState) accessInput(interactivePINVerified bool) adultbridge.AccessInput {
	return adultbridge.AccessInput{
		PlatformEnabled:          true,
		OrgEntitled:              s.orgEntitled,
		HasAccessAdultPermission: slices.Contains(s.policy.Permissions, permissioncatalog.AccessAdult),
		IsPreviewOrBrowseOnly:    s.policy.PreviewOnly || !s.policy.PlaybackAllowed,
		ProfileOptedIn:           s.profileAccess.OptedIn,
		AgeConfirmed:             s.profileAccess.AgeConfirmed(),
		IsChildProfile:           s.profile.IsChild,
		MaxContentRating:         strings.TrimSpace(s.profile.MaxContentRating),
		MaxAdvisoryAge:           s.profile.MaxAdvisoryAge,
		HasPIN:                   s.profile.PINHash != "",
		InteractivePINVerified:   interactivePINVerified,
	}
}

func (h *BloemAdultBridgeHandler) loadViewerState(ctx context.Context, userID int, profileID string) (viewerAdultState, string) {
	if h == nil || h.store == nil || h.users == nil || h.profiles == nil || h.policy == nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	user, err := h.users.GetByID(ctx, userID)
	if err != nil || user == nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	if !user.Enabled {
		return viewerAdultState{}, adultReasonAccountDisabled
	}
	profile, err := h.profiles.GetProfile(ctx, userID, profileID)
	if err != nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	if profile == nil {
		return viewerAdultState{}, adultReasonProfileNotFound
	}
	orgID, reason := resolveViewerOrganization(ctx, userID, profile)
	if reason != "" {
		return viewerAdultState{}, reason
	}
	return h.loadTierState(ctx, orgID, user, profile)
}

func (h *BloemAdultBridgeHandler) loadTierState(
	ctx context.Context,
	orgID uuid.UUID,
	user *models.User,
	profile *userstore.Profile,
) (viewerAdultState, string) {
	ent, err := h.store.GetOrganizationEntitlement(ctx, orgID)
	if err != nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	policy, err := h.policy.ResolvePolicy(ctx, user, profile.ID, orgID)
	if err != nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	acc, err := h.store.GetProfileAccess(ctx, user.ID, profile.ID)
	if err != nil {
		return viewerAdultState{}, adultReasonEvaluationError
	}
	return viewerAdultState{
		orgID:         orgID,
		user:          user,
		profile:       profile,
		policy:        policy,
		orgEntitled:   ent.Enabled,
		profileAccess: acc,
	}, ""
}

func (h *BloemAdultBridgeHandler) evaluateLiveSubject(
	ctx context.Context,
	orgID uuid.UUID,
	userID int,
	profileID string,
	expectedUnlockedRev int64,
) (bool, string) {
	if !h.cfg.Enabled() {
		return false, adultbridge.DenyPlatformDisabled
	}
	if h == nil || h.store == nil || h.users == nil || h.profiles == nil || h.policy == nil || h.tenants == nil {
		return false, adultReasonEvaluationError
	}
	user, err := h.users.GetByID(ctx, userID)
	if err != nil || user == nil {
		return false, adultReasonEvaluationError
	}
	if !user.Enabled {
		return false, adultReasonAccountDisabled
	}
	// The launch path and every ordinary request refuse a suspended
	// organization or an inactive membership; a live sidecar session ends
	// on the same rule at its next check.
	if _, err := h.tenants.ResolveProfile(ctx, userID, orgID); err != nil {
		return false, adultReasonOrgMismatch
	}
	profile, err := h.profiles.GetProfile(ctx, userID, profileID)
	if err != nil {
		return false, adultReasonEvaluationError
	}
	if profile == nil {
		return false, adultReasonProfileNotFound
	}
	if profile.OrganizationID != "" && profile.OrganizationID != orgID.String() {
		return false, adultReasonOrgMismatch
	}
	state, reason := h.loadTierState(ctx, orgID, user, profile)
	if reason != "" {
		return false, reason
	}
	decision := adultbridge.EvaluateAccess(state.accessInput(true))
	if !decision.Allowed {
		return false, decision.DenyReason
	}
	if expectedUnlockedRev <= 0 || state.profileAccess.UnlockedRev != expectedUnlockedRev {
		return false, adultReasonRevoked
	}
	return true, ""
}

func (h *BloemAdultBridgeHandler) requireInteractiveViewer(w http.ResponseWriter, r *http.Request) (*auth.Claims, string, bool) {
	claims := apimw.GetClaims(r.Context())
	if claims == nil || claims.UserID <= 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return nil, "", false
	}
	if !isInteractiveLoginSession(claims) {
		writeError(w, http.StatusForbidden, adultReasonInteractiveRequired, "Interactive login session required")
		return nil, "", false
	}
	profileID := activeProfileID(r)
	if profileID == "" {
		writeError(w, http.StatusBadRequest, adultReasonProfileRequired, "Active profile is required")
		return nil, "", false
	}
	return claims, profileID, true
}

func (h *BloemAdultBridgeHandler) requireBridgeSecret(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || !h.cfg.ValidateBridgeSecret(r.Header.Get(headerAdultBridgeSecret)) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Invalid bridge credentials")
		return false
	}
	return true
}

func (h *BloemAdultBridgeHandler) requirePlatformAdmin(w http.ResponseWriter, r *http.Request) (auth.AdminContextClaims, bool) {
	claims, ok := apimw.GetAdminContextClaims(r.Context())
	if !ok || claims.Scope != auth.AdminScopePlatform || claims.AccountID <= 0 {
		writeError(w, http.StatusForbidden, "insufficient_platform_authority", "Platform administrator authority required")
		return auth.AdminContextClaims{}, false
	}
	if h == nil || h.store == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant administration is unavailable")
		return auth.AdminContextClaims{}, false
	}
	return claims, true
}

func (h *BloemAdultBridgeHandler) resolveAdminOrganization(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := chi.URLParam(r, "organization_id")
	if raw == "" {
		raw = chi.URLParam(r, "id")
	}
	orgID, err := uuid.Parse(raw)
	if err != nil || orgID == uuid.Nil {
		writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
		return uuid.Nil, false
	}
	if h.organizations != nil {
		exists, checkErr := h.organizations.OrganizationExists(r.Context(), orgID)
		if checkErr != nil {
			writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant administration is unavailable")
			return uuid.Nil, false
		}
		if !exists {
			writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
			return uuid.Nil, false
		}
	}
	return orgID, true
}

func (h *BloemAdultBridgeHandler) verifyLaunchPIN(
	r *http.Request,
	claims *auth.Claims,
	profile *userstore.Profile,
	pin string,
) (bool, error) {
	if profile == nil || profile.PINHash == "" {
		return false, nil
	}
	if pin != "" {
		return h.verifySubmittedPIN(r.Context(), claims.UserID, profile, pin)
	}
	return h.hasInteractiveProfileProof(r, claims, profile), nil
}

func (h *BloemAdultBridgeHandler) verifySubmittedPIN(
	ctx context.Context,
	userID int,
	profile *userstore.Profile,
	pin string,
) (bool, error) {
	if len(pin) > 72 {
		return false, nil
	}
	attemptKey := ratelimit.ProfilePINKey(userID, profile.ID)
	if h.pinAttempts != nil {
		if retryAfter, ok := h.pinAttempts.Reserve(ctx, attemptKey); !ok {
			return false, PINLockedError(retryAfter)
		}
	}
	valid, err := h.pinVerifier.VerifyPIN(ctx, userID, profile, pin)
	if err != nil {
		return false, err
	}
	if valid && h.pinAttempts != nil {
		h.pinAttempts.Reset(ctx, attemptKey)
	}
	return valid, nil
}

func (h *BloemAdultBridgeHandler) hasInteractiveProfileProof(
	r *http.Request,
	claims *auth.Claims,
	profile *userstore.Profile,
) bool {
	if claims == nil || profile == nil || profile.PINHash == "" {
		return false
	}
	if token := strings.TrimSpace(r.Header.Get("X-Profile-Token")); token != "" && h.profileTokens != nil {
		parsed, err := h.profileTokens.Validate(token)
		if err == nil && parsed != nil &&
			parsed.UserID == claims.UserID &&
			parsed.SessionID == claims.SessionID &&
			parsed.ProfileID == profile.ID &&
			parsed.PINRevision == profile.PINRevision {
			return true
		}
	}
	if scope, ok := access.GetScope(r.Context()); ok {
		return scope.UserID == claims.UserID &&
			scope.ProfileID == profile.ID &&
			scope.ProfileVerified &&
			!scope.PINVerificationSkipped &&
			(scope.ProfilePINRevision == 0 || scope.ProfilePINRevision == profile.PINRevision)
	}
	return false
}

func (h *BloemAdultBridgeHandler) writeProfileStoreError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, adultbridge.ErrProfileNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Profile not found")
		return
	}
	slog.ErrorContext(r.Context(), "updating adult profile access", "component", "api", "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "Failed to update adult profile access")
}

func isInteractiveLoginSession(claims *auth.Claims) bool {
	return claims != nil &&
		claims.UserID > 0 &&
		claims.TokenType == auth.TokenTypeAccess &&
		claims.IsOwnLoginSession()
}

func activeProfileID(r *http.Request) string {
	if id := strings.TrimSpace(apimw.GetProfileID(r.Context())); id != "" {
		return id
	}
	if scope, ok := access.GetScope(r.Context()); ok && strings.TrimSpace(scope.ProfileID) != "" {
		return strings.TrimSpace(scope.ProfileID)
	}
	return strings.TrimSpace(r.Header.Get("X-Profile-Id"))
}

func resolveViewerOrganization(ctx context.Context, userID int, profile *userstore.Profile) (uuid.UUID, string) {
	if t, ok := tenancy.FromContext(ctx); ok {
		usable := t.OrganizationStatus == tenancy.OrganizationActive ||
			(t.OrganizationStatus == tenancy.OrganizationInitializing && t.Legacy && t.OrganizationDefault)
		if t.AccountID != userID || t.OrganizationID == uuid.Nil || !usable || t.MembershipStatus != tenancy.MembershipActive {
			return uuid.Nil, adultReasonOrgMismatch
		}
		if profile.OrganizationID != "" && profile.OrganizationID != t.OrganizationID.String() {
			return uuid.Nil, adultReasonOrgMismatch
		}
		return t.OrganizationID, ""
	}
	orgID, err := uuid.Parse(strings.TrimSpace(profile.OrganizationID))
	if err != nil || orgID == uuid.Nil {
		return uuid.Nil, adultReasonOrgMismatch
	}
	return orgID, ""
}

func buildCapabilityResponse(state viewerAdultState, decision adultbridge.AccessDecision) BloemAdultCapabilityResponse {
	if decision.Allowed {
		return BloemAdultCapabilityResponse{
			Available:     true,
			Enabled:       true,
			OptedIn:       true,
			PinConfigured: true,
			PinRequired:   true,
		}
	}
	switch decision.DenyReason {
	case adultbridge.DenyPINRequired, adultbridge.DenyProfileNotOptedIn, adultbridge.DenyAgeConfirmationRequired:
		return BloemAdultCapabilityResponse{
			Available:     true,
			Enabled:       false,
			OptedIn:       state.profileAccess.OptedIn,
			PinConfigured: state.profile.PINHash != "",
			PinRequired:   true,
			Reason:        decision.DenyReason,
		}
	default:
		return BloemAdultCapabilityResponse{
			Available:     false,
			Enabled:       false,
			OptedIn:       false,
			PinConfigured: false,
			PinRequired:   true,
			Reason:        decision.DenyReason,
		}
	}
}

func toProfileAccessResponse(acc adultbridge.ProfileAccess) BloemAdultProfileAccessResponse {
	return BloemAdultProfileAccessResponse{
		OptedIn:        acc.OptedIn,
		AgeConfirmed:   acc.AgeConfirmed(),
		AgeConfirmedAt: acc.AgeConfirmedAt,
		UnlockedRev:    acc.UnlockedRev,
	}
}

func toOrgEntitlementResponse(ent adultbridge.OrganizationEntitlement) BloemAdultOrgEntitlementResponse {
	resp := BloemAdultOrgEntitlementResponse{
		OrganizationID:  ent.OrganizationID.String(),
		Enabled:         ent.Enabled,
		UpdatedByUserID: ent.UpdatedByUserID,
	}
	if !ent.UpdatedAt.IsZero() {
		ts := ent.UpdatedAt.UTC()
		resp.UpdatedAt = &ts
	}
	return resp
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) bool {
	if r.Body == nil {
		if allowEmpty {
			return true
		}
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid request body")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, adultBridgeBodyLimit))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid request body")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if allowEmpty {
			return true
		}
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid request body")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid request body")
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid request body")
		return false
	}
	return true
}

func formatRetryAfter(seconds int) string {
	if seconds <= 0 {
		return "1"
	}
	return strconv.Itoa(seconds)
}
