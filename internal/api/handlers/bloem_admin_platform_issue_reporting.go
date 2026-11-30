package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/issuereporting"
)

// BloemIssueReportingStore is the per-organization issue reporting switch
// (internal/issuereporting). Silo's own Issues settings stay the platform
// switch.
type BloemIssueReportingStore interface {
	Enabled(ctx context.Context, organizationID uuid.UUID) (bool, error)
	Set(ctx context.Context, organizationID uuid.UUID, enabled bool, actorAccountID int) error
}

// BloemOrganizationIssueReporting is an organization's issue reporting
// switch.
type BloemOrganizationIssueReporting struct {
	Enabled bool `json:"enabled"`
}

// SetIssueReporting gives the handler the per-organization switch.
func (h *BloemAdminPlatformHandler) SetIssueReporting(store BloemIssueReportingStore) {
	if h != nil {
		h.issueReporting = store
	}
}

// HandleGetOrganizationIssueReporting reads whether an organization's viewers
// may report issues.
func (h *BloemAdminPlatformHandler) HandleGetOrganizationIssueReporting(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatform(w, r) {
		return
	}
	organizationID, ok := h.issueReportingOrganization(w, r)
	if !ok {
		return
	}
	enabled, err := h.issueReporting.Enabled(r.Context(), organizationID)
	if err != nil {
		slog.ErrorContext(r.Context(), "reading organization issue reporting", "component", "api", "organization_id", organizationID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to read the issue reporting setting")
		return
	}
	writeJSON(w, http.StatusOK, BloemOrganizationIssueReporting{Enabled: enabled})
}

// HandleSetOrganizationIssueReporting turns an organization's issue reporting
// on or off.
func (h *BloemAdminPlatformHandler) HandleSetOrganizationIssueReporting(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.requirePlatformMutation(w, r)
	if !ok {
		return
	}
	organizationID, ok := h.issueReportingOrganization(w, r)
	if !ok {
		return
	}
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeAdminPlatformJSON(w, r, &request) {
		return
	}
	if request.Enabled == nil {
		writeAdminValidation(w, map[string]string{"enabled": "is required"})
		return
	}
	err := h.issueReporting.Set(r.Context(), organizationID, *request.Enabled, claims.AccountID)
	if errors.Is(err, issuereporting.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "storing organization issue reporting", "component", "api", "organization_id", organizationID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to store the issue reporting setting")
		return
	}
	writeJSON(w, http.StatusOK, BloemOrganizationIssueReporting{Enabled: *request.Enabled})
}

// issueReportingOrganization reads the path's organization and checks that it
// exists and the switch is wired.
func (h *BloemAdminPlatformHandler) issueReportingOrganization(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if h.issueReporting == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant administration is unavailable")
		return uuid.Nil, false
	}
	organizationID, ok := adminPlatformPathUUID(w, r, "id")
	if !ok {
		return uuid.Nil, false
	}
	if _, err := h.store.GetOrganizationSummary(r.Context(), organizationID); err != nil {
		h.writeStoreError(w, r, err, organizationID, uuid.Nil)
		return uuid.Nil, false
	}
	return organizationID, true
}
