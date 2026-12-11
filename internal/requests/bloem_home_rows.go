package requests

import (
	"context"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// TenantRequestedTitlesReader wraps a Service so Home request rows (Your
// Requests, Recently Requested) only return titles requested within the
// viewer's resolved organization. Outside an organization context (such as
// standalone unit tests) it delegates straight to Service.
type TenantRequestedTitlesReader struct {
	svc *Service
}

// TenantRequestedTitles returns a RequestedTitlesReader scoped to the tenant
// on ctx when one is present.
func TenantRequestedTitles(svc *Service) *TenantRequestedTitlesReader {
	if svc == nil {
		return nil
	}
	return &TenantRequestedTitlesReader{svc: svc}
}

// AvailableRequestedContentIDs mirrors Service.AvailableRequestedContentIDs
// while bounding the underlying request listing to the request's organization.
func (r *TenantRequestedTitlesReader) AvailableRequestedContentIDs(ctx context.Context, userID int, profileID string) ([]string, error) {
	if r == nil || r.svc == nil {
		return nil, nil
	}
	tenant, ok := tenancy.FromContext(ctx)
	if !ok || tenant.OrganizationID == uuid.Nil {
		return r.svc.AvailableRequestedContentIDs(ctx, userID, profileID)
	}
	if (userID > 0) != (profileID != "") {
		return nil, nil
	}
	enabled, err := r.svc.RequestsEnabled(ctx)
	if err != nil || !enabled {
		return nil, err
	}
	bounded, ok := r.svc.store.(tenantBoundedStore)
	if !ok {
		return nil, nil
	}
	filter := ListFilter{
		Outcome:              OutcomeActive,
		RequestedByUserID:    userID,
		RequestedByProfileID: profileID,
		AvailableCandidates:  true,
		Limit:                maxRequestListLimit,
	}
	var reqs []*Request
	for len(reqs) < requestedRowWindow {
		page, err := bounded.ListAdminInOrganization(ctx, tenant.OrganizationID, filter)
		if err != nil {
			return nil, err
		}
		reqs = append(reqs, page...)
		if len(page) < filter.Limit {
			break
		}
		last := page[len(page)-1]
		filter.Before = &RequestPageKey{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	if err := r.svc.attachLibraryContent(withoutPresenceBackfill(ctx), reqs...); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(reqs))
	seen := make(map[string]struct{}, len(reqs))
	for _, req := range reqs {
		if req.State() != StateAvailable {
			continue
		}
		if _, dup := seen[req.LibraryContentID]; dup {
			continue
		}
		seen[req.LibraryContentID] = struct{}{}
		ids = append(ids, req.LibraryContentID)
	}
	return ids, nil
}
