package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// BloemPlatformOrgLibraryStore manages platform-owned media folder
// entitlements granted to an organization. *resourcetenancy.Store satisfies
// this interface.
type BloemPlatformOrgLibraryStore interface {
	ListPlatformLibrariesForOrganization(ctx context.Context, organizationID uuid.UUID) ([]resourcetenancy.PlatformLibraryGrant, error)
	GrantPlatformLibrary(ctx context.Context, organizationID uuid.UUID, folderID int64, actor resourcetenancy.Actor) (resourcetenancy.PlatformLibraryGrantResult, error)
	RevokePlatformLibrary(ctx context.Context, organizationID uuid.UUID, folderID int64) (resourcetenancy.PlatformLibraryRevokeResult, error)
}

var _ BloemPlatformOrgLibraryStore = (*resourcetenancy.Store)(nil)

// BloemPlatformOrgLibrariesHandler serves platform-admin management of which
// platform libraries are granted to an organization:
//   - GET    /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries
//   - PUT    /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries/{folder_id}
//   - DELETE /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries/{folder_id}
type BloemPlatformOrgLibrariesHandler struct {
	store BloemPlatformOrgLibraryStore
}

// NewBloemPlatformOrgLibrariesHandler constructs the platform organization
// library grant/revoke handler.
func NewBloemPlatformOrgLibrariesHandler(store BloemPlatformOrgLibraryStore) *BloemPlatformOrgLibrariesHandler {
	return &BloemPlatformOrgLibrariesHandler{store: store}
}

// HandleList serves GET /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries.
func (h *BloemPlatformOrgLibrariesHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requirePlatformActor(w, r); !ok {
		return
	}
	organizationID, ok := platformOrgLibraryOrganizationID(w, r)
	if !ok {
		return
	}
	items, err := h.store.ListPlatformLibrariesForOrganization(r.Context(), organizationID)
	if err != nil {
		writePlatformOrgLibraryError(w, err)
		return
	}
	if items == nil {
		items = make([]resourcetenancy.PlatformLibraryGrant, 0)
	}
	writeJSON(w, http.StatusOK, struct {
		Libraries []resourcetenancy.PlatformLibraryGrant `json:"libraries"`
	}{Libraries: items})
}

// HandleGrant serves PUT /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries/{folder_id}.
func (h *BloemPlatformOrgLibrariesHandler) HandleGrant(w http.ResponseWriter, r *http.Request) {
	actorAccountID, ok := h.requirePlatformActor(w, r)
	if !ok {
		return
	}
	organizationID, ok := platformOrgLibraryOrganizationID(w, r)
	if !ok {
		return
	}
	folderID, ok := bloemPositivePathID(w, r, "folder_id")
	if !ok {
		return
	}
	result, err := h.store.GrantPlatformLibrary(r.Context(), organizationID, folderID, resourcetenancy.Actor{AccountID: &actorAccountID})
	if err != nil {
		writePlatformOrgLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// HandleRevoke serves DELETE /api/bloem/v2/admin/platform/organizations/{organization_id}/libraries/{folder_id}.
func (h *BloemPlatformOrgLibrariesHandler) HandleRevoke(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requirePlatformActor(w, r); !ok {
		return
	}
	organizationID, ok := platformOrgLibraryOrganizationID(w, r)
	if !ok {
		return
	}
	folderID, ok := bloemPositivePathID(w, r, "folder_id")
	if !ok {
		return
	}
	result, err := h.store.RevokePlatformLibrary(r.Context(), organizationID, folderID)
	if err != nil {
		writePlatformOrgLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *BloemPlatformOrgLibrariesHandler) requirePlatformActor(w http.ResponseWriter, r *http.Request) (int, bool) {
	actorID, ok := bloemPlatformAdminActor(r)
	if !ok {
		writeError(w, http.StatusForbidden, "insufficient_platform_authority", "Platform administrator authority required")
		return 0, false
	}
	if h == nil || h.store == nil {
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant administration is unavailable")
		return 0, false
	}
	return actorID, true
}

func platformOrgLibraryOrganizationID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := strings.TrimSpace(chi.URLParam(r, "organization_id"))
	if raw == "" {
		raw = strings.TrimSpace(chi.URLParam(r, "id"))
	}
	organizationID, err := uuid.Parse(raw)
	if err != nil || organizationID == uuid.Nil {
		writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
		return uuid.Nil, false
	}
	return organizationID, true
}

func writePlatformOrgLibraryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenancy.ErrOrganizationNotFound), errors.Is(err, resourcetenancy.ErrResourceHidden):
		writeError(w, http.StatusNotFound, "not_found", "Administrative resource not found")
	case errors.Is(err, resourcetenancy.ErrNotPlatformLibrary):
		writeAdminValidation(w, map[string]string{"folder_id": "must identify a platform-owned library"})
	case errors.Is(err, resourcetenancy.ErrInvalidRoot):
		writeAdminValidation(w, map[string]string{"folder_id": "must be a positive library id"})
	case errors.Is(err, resourcetenancy.ErrInvalidActor):
		writeError(w, http.StatusForbidden, "insufficient_platform_authority", "Platform administrator authority required")
	default:
		writeError(w, http.StatusServiceUnavailable, "tenant_unavailable", "Tenant administration is unavailable")
	}
}
