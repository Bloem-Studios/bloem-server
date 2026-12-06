package handlers

// The tenant admin API (bloem-park growth G2): the contract bloem-park's
// media adapter speaks — create (idempotent on the external service claim),
// list/get with live usage, limits in place, freeze/thaw, destroy. Park only
// STATES entitlements here; enforcement lives at membership provisioning
// (the slot quota, see AdminHandler.HandleCreateUser) and playback
// admission (the tenant transcode pool + the frozen flag, see
// internal/playback/session.go).
//
// A tenant IS an organization (internal/tenancy) — not a parallel entity —
// so Destroy is a soft retirement of that organization (see
// tenancy.Store.DeleteTenantOrganization for why a hard delete is unsafe
// here), and it runs BEFORE member accounts are deleted through the user
// repository: organizations.owner_account_id is RESTRICT, and retiring the
// organization first is what clears that reference.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type organizationLimitsStore interface {
	UpdateOrganizationLimits(ctx context.Context, id uuid.UUID, slots, transcodes int) (tenancy.TenantOrganization, error)
}

// AdminTenantsHandler serves /api/bloem/v2/admin/platform/tenants and canonical
// organization limits under /api/bloem/v2/admin/platform/organizations/{id}/limits.
type AdminTenantsHandler struct {
	store   *tenancy.Store
	limits  organizationLimitsStore
	members *tenancy.MemberService
}

// NewAdminTenantsHandler builds the handler.
func NewAdminTenantsHandler(store *tenancy.Store, members *tenancy.MemberService) *AdminTenantsHandler {
	var limits organizationLimitsStore
	if store != nil {
		limits = store
	}
	return &AdminTenantsHandler{store: store, limits: limits, members: members}
}

// tenantResponse is the wire shape the park adapter decodes. Field names
// are pinned on both sides; changing one without the other strands
// provisioning.
type tenantResponse struct {
	TenantID    string `json:"tenant_id"`
	Name        string `json:"name"`
	ExternalRef struct {
		OperatorID string `json:"operator_id"`
		ServiceID  string `json:"service_id"`
	} `json:"external_ref"`
	Limits struct {
		Slots      int `json:"slots"`
		Transcodes int `json:"transcodes"`
	} `json:"limits"`
	Usage struct {
		SlotsUsed int `json:"slots_used"`
	} `json:"usage"`
	Frozen                     bool   `json:"frozen"`
	FrozenReason               string `json:"frozen_reason,omitempty"`
	AppliedEntitlementRevision int64  `json:"applied_entitlement_revision,omitempty"`
}

func toTenantResponse(t tenancy.TenantOrganization) tenantResponse {
	var resp tenantResponse
	resp.TenantID = t.ID.String()
	resp.Name = t.Name
	resp.ExternalRef.OperatorID = t.ExternalOperatorID
	resp.ExternalRef.ServiceID = t.ExternalServiceID
	resp.Limits.Slots = t.Slots
	resp.Limits.Transcodes = t.Transcodes
	resp.Usage.SlotsUsed = t.SlotsUsed
	resp.Frozen = t.Frozen
	resp.FrozenReason = t.FrozenReason
	resp.AppliedEntitlementRevision = t.AppliedEntitlementRevision
	return resp
}

// tenantID parses the path id (or organization_id) as an organization UUID —
// accepting both chi URL params and standard net/http PathValue so routes work
// cleanly under /admin/platform/tenants/{id} and /admin/platform/organizations/{id}.
// A malformed or unrecognized id is refused identically as 404.
func (h *AdminTenantsHandler) tenantID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := organizationPathParam(r, "id", "organization_id")
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		writeError(w, http.StatusNotFound, "not_found", "No such tenant")
		return uuid.Nil, false
	}
	return id, true
}

func organizationPathParam(r *http.Request, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(chi.URLParam(r, name)); v != "" {
			return v
		}
		if v := strings.TrimSpace(r.PathValue(name)); v != "" {
			return v
		}
	}
	return ""
}

// HandleCreate handles POST /admin/tenants — idempotent on
// external_ref.service_id, so a replayed park fulfill job adopts the SAME
// tenant organization instead of minting a second one.
func (h *AdminTenantsHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	var req struct {
		Name        string `json:"name"`
		ExternalRef struct {
			OperatorID string `json:"operator_id"`
			ServiceID  string `json:"service_id"`
		} `json:"external_ref"`
		Limits struct {
			Slots      int `json:"slots"`
			Transcodes int `json:"transcodes"`
		} `json:"limits"`
		EntitlementTemplateKey      string `json:"entitlement_template_key"`
		EntitlementTemplateRevision int64  `json:"entitlement_template_revision"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	input := tenancy.CreateTenantOrganizationInput{
		Name:                        req.Name,
		ExternalOperatorID:          req.ExternalRef.OperatorID,
		ExternalServiceID:           req.ExternalRef.ServiceID,
		Slots:                       req.Limits.Slots,
		Transcodes:                  req.Limits.Transcodes,
		EntitlementTemplateKey:      req.EntitlementTemplateKey,
		EntitlementTemplateRevision: req.EntitlementTemplateRevision,
	}
	tenant, err := h.store.CreateTenantOrganization(r.Context(), input)
	if err != nil {
		if errors.Is(err, tenancy.ErrTenantOrganizationInvalid) {
			writeError(w, http.StatusUnprocessableEntity, "validation",
				"A tenant needs a name, an external service reference, and at least one slot")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create tenant")
		return
	}
	writeJSON(w, http.StatusCreated, toTenantResponse(tenant))
}

// HandleList handles GET /admin/tenants — the reconcile sweep's observed
// side, and a bare array: the park adapter decodes []tenantBody directly.
func (h *AdminTenantsHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListTenantOrganizations(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list tenants")
		return
	}
	out := make([]tenantResponse, 0, len(list))
	for _, tenant := range list {
		out = append(out, toTenantResponse(tenant))
	}
	writeJSON(w, http.StatusOK, out)
}

// HandleGet handles GET /admin/tenants/{id}.
func (h *AdminTenantsHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	tenant, err := h.store.GetTenantOrganization(r.Context(), id)
	if err != nil {
		h.writeRepoError(w, err, "Failed to load tenant")
		return
	}
	writeJSON(w, http.StatusOK, toTenantResponse(tenant))
}

// HandleUpdateLimits handles PATCH /admin/platform/organizations/{id}/limits
// and PATCH /admin/platform/tenants/{id}/limits — a limits change applied in
// place for any organization (both reseller-provisioned and UI-created). A
// downgrade below the members in use freezes the organization immediately
// until members are removed.
func (h *AdminTenantsHandler) HandleUpdateLimits(w http.ResponseWriter, r *http.Request) {
	id, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	if h == nil || h.limits == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant limits update is temporarily unavailable")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	var req struct {
		Slots      int `json:"slots"`
		Transcodes int `json:"transcodes"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	if req.Slots < 1 || req.Transcodes < 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation", "A tenant needs at least one slot")
		return
	}
	tenant, err := h.limits.UpdateOrganizationLimits(r.Context(), id, req.Slots, req.Transcodes)
	if err != nil {
		if errors.Is(err, tenancy.ErrTenantOrganizationInvalid) {
			writeError(w, http.StatusUnprocessableEntity, "validation", "A tenant needs at least one slot")
			return
		}
		h.writeRepoError(w, err, "Failed to update tenant limits")
		return
	}
	writeJSON(w, http.StatusOK, toTenantResponse(tenant))
}

// HandleFreeze handles POST /admin/tenants/{id}/freeze (park's dunning
// suspend): playback blocked, members locked out of new sessions, data kept.
func (h *AdminTenantsHandler) HandleFreeze(w http.ResponseWriter, r *http.Request) {
	h.setFrozen(w, r, true)
}

// HandleThaw handles POST /admin/tenants/{id}/thaw. A tenant still over its
// slot quota re-freezes as a quota freeze — the downgrade ruling holds.
func (h *AdminTenantsHandler) HandleThaw(w http.ResponseWriter, r *http.Request) {
	h.setFrozen(w, r, false)
}

func (h *AdminTenantsHandler) setFrozen(w http.ResponseWriter, r *http.Request, frozen bool) {
	id, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	if _, err := h.store.SetTenantOrganizationFrozen(r.Context(), id, frozen); err != nil {
		h.writeRepoError(w, err, "Failed to update tenant state")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleDelete retires a tenant and removes only its memberships. Accounts
// that own another organization or hold a platform obligation are preserved.
func (h *AdminTenantsHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := h.tenantID(w, r)
	if !ok {
		return
	}
	if h.members == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant retirement is temporarily unavailable")
		return
	}
	if err := h.members.RetireOrganization(r.Context(), id); err != nil {
		h.writeRepoError(w, err, "Failed to delete tenant")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AdminTenantsHandler) writeRepoError(w http.ResponseWriter, err error, fallback string) {
	if errors.Is(err, tenancy.ErrTenantOrganizationNotFound) || errors.Is(err, tenancy.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "No such tenant")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal_error", fallback)
}
