package apiv2

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// BloemIssueReporting reads an organization's issue reporting switch
// (internal/issuereporting). Silo's issue_settings.enabled stays the platform
// switch; a viewer reports only while both are on.
type BloemIssueReporting interface {
	Enabled(ctx context.Context, organizationID uuid.UUID) (bool, error)
}

// Silo's viewer issue operations that a switched-off organization answers as
// disabled. Reads of a viewer's own reports, and resolving or withdrawing one,
// stay open: they add nothing for the administrators to handle.
const opGetIssueStatus = "getIssueStatus"

var bloemIssueReportingWrites = map[string]bool{
	"createIssueReport":     true,
	"addIssueReportComment": true,
	"reopenIssueReport":     true,
}

// bloemIssueReportingGate answers the request itself when the acting
// organization has issue reporting turned off, and reports whether it did.
// The status read then says the capability is disabled, so clients hide
// reporting, and a new report, comment or reopen is refused as Silo refuses
// them while its platform switch is off.
func bloemIssueReportingGate(deps Dependencies, ctx huma.Context) bool {
	op := ctx.Operation().OperationID
	if deps.IssueReporting == nil || (op != opGetIssueStatus && !bloemIssueReportingWrites[op]) {
		return false
	}
	tenant, ok := tenancy.FromContext(ctx.Context())
	if !ok || tenant.OrganizationID == uuid.Nil {
		return false
	}
	r, w := humachi.Unwrap(ctx)
	enabled, err := deps.IssueReporting.Enabled(ctx.Context(), tenant.OrganizationID)
	if err != nil {
		slog.ErrorContext(ctx.Context(), "reading organization issue reporting", "component", "api", "organization_id", tenant.OrganizationID, "error", err)
		writeProblem(w, r, NewProblem(TypeInternalError, "Failed to read the issue reporting setting."))
		return true
	}
	if enabled {
		return false
	}
	if op != opGetIssueStatus {
		writeProblem(w, r, CapabilityProblem(StateDisabled, "issues"))
		return true
	}
	allowed := false
	body, _ := json.Marshal(IssueFeatureStatus{
		Capability: Capability{Revision: "bloem-organization-off", State: StateDisabled, Allowed: &allowed},
		Categories: []string{},
	})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return true
}
