package apiv2

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/livetv"
)

// BloemOrganizationBrandingAssetForm is the multipart upload form for canonical organization branding assets.
type BloemOrganizationBrandingAssetForm struct {
	File huma.FormFile `form:"file" contentType:"image/png,image/jpeg,image/webp,image/x-icon,image/vnd.microsoft.icon,image/svg+xml" required:"true" doc:"The image: PNG, JPEG or WebP for every kind; favicon also accepts ICO and SVG. Per-kind caps: 8 MiB (wordmark, mark), 1 MiB (favicon), 12 MiB (login_bg)."`
}

// BloemOrganizationBrandingAssetInput wraps the canonical organization branding asset upload request.
type BloemOrganizationBrandingAssetInput struct {
	ID      string `path:"id" doc:"The organization ID (UUID)."`
	Kind    string `path:"kind" enum:"wordmark,mark,favicon,login_bg" doc:"Branding asset slot" example:"mark"`
	RawBody huma.MultipartFormFiles[BloemOrganizationBrandingAssetForm]
}

func registerBloemPhase3Document(reg *Registry) {
	registerBloemLiveTVWave2Document(reg)
	registerBloemCanonicalOrganizationStorefrontDocument(reg)
}

func registerBloemLiveTVWave2Document(reg *Registry) {
	{
		op := bloemLiveTVDocumentOp(reg, http.MethodGet, "/livetv/guide/search", "searchBloemLiveTVGuide",
			"Search upcoming and airing Live TV guide programs across enabled channels.", http.StatusOK, bloemLiveTVViewer)
		bloemDocumentQuery(&op, "q", "Case-insensitive search text matched against title, subtitle, description, and genres.", "string")
		bloemDocumentQuery(&op, "from", "RFC3339 start of search window (defaults to now).", "string")
		bloemDocumentQuery(&op, "to", "RFC3339 end of search window (defaults to 7 days from start).", "string")
		bloemDocumentQuery(&op, "limit", "Maximum results (default 50, max 200).", "integer")
		registerBloemChiDocument[struct{}, bloemJSONOutput[livetv.GuideSearchResponse]](reg, op)
	}
	{
		op := bloemLiveTVDocumentOp(reg, http.MethodGet, "/livetv/recordings/conflicts", "checkBloemLiveTVRecordingConflicts",
			"Check whether scheduling a recording in a window would exceed the channel tuner or provider connection limit.", http.StatusOK, bloemLiveTVViewer)
		bloemDocumentQuery(&op, "channel_id", "Channel ID to check.", "string")
		bloemDocumentQuery(&op, "start", "RFC3339 recording start time.", "string")
		bloemDocumentQuery(&op, "stop", "RFC3339 recording stop time.", "string")
		registerBloemChiDocument[struct{}, bloemJSONOutput[livetv.RecordingConflictCheckResponse]](reg, op)
	}
	{
		op := bloemLiveTVDocumentOp(reg, http.MethodGet, "/livetv/admin/channels/health", "listBloemLiveTVChannelHealth",
			"Read in-memory tune and probe health status for Live TV channels.", http.StatusOK, bloemLiveTVAdmin)
		registerBloemChiDocument[struct{}, bloemJSONOutput[livetv.ChannelHealthListResponse]](reg, op)
	}
	{
		op := bloemLiveTVDocumentOp(reg, http.MethodPost, "/livetv/admin/channels/{id}/test", "probeBloemLiveTVChannel",
			"Run a bounded upstream connectivity probe for a Live TV channel.", http.StatusOK, bloemLiveTVAdmin)
		bloemDocumentPathParameters(&op)
		registerBloemChiDocument[struct{}, bloemJSONOutput[livetv.ChannelProbeResult]](reg, op)
	}
}

func registerBloemCanonicalOrganizationStorefrontDocument(reg *Registry) {
	notFound := "not_found: no such organization (a malformed ID answers the same)."
	defaultOrg := "default_organization: the default organization uses the server's branding settings."

	limits := bloemStorefrontOp(reg, http.MethodPatch, "/organizations/{id}/limits", "updateBloemPlatformOrganizationLimits",
		"Change seats and shared conversions for any organization.", http.StatusOK, map[int]string{
			400: "invalid_json: the body is not valid JSON.",
			404: notFound,
			422: "validation: slots must be at least 1 and transcodes 0 or more.",
		})
	registerBloemChiDocument[BloemTenantLimitsInput, BloemTenantOutput](reg, limits)

	list := bloemStorefrontOp(reg, http.MethodGet, "/organizations/{id}/domains", "listBloemPlatformOrganizationDomains",
		"List an organization's registered domains.", http.StatusOK, map[int]string{404: notFound})
	registerBloemChiDocument[BloemTenantDomainsPathInput, BloemTenantDomainsOutput](reg, list)

	add := bloemStorefrontOp(reg, http.MethodPost, "/organizations/{id}/domains", "addBloemPlatformOrganizationDomain",
		"Register a domain to an organization.", http.StatusCreated, map[int]string{
			400: "invalid_json: the body is not valid JSON.", 404: notFound,
			409: "domain_taken: the host is already registered.",
			422: "invalid_host: a host is a lower-case name with at least one dot, without scheme, port or path.",
		})
	registerBloemChiDocument[BloemTenantDomainCreateInput, BloemTenantDomainOutput](reg, add)

	primary := bloemStorefrontOp(reg, http.MethodPut, "/organizations/{id}/domains/{host}/primary", "setBloemPlatformOrganizationPrimaryDomain",
		"Make a domain the organization's primary.", http.StatusNoContent, map[int]string{404: "not_found: no such organization, or it has no such domain."})
	registerBloemChiDocument[BloemTenantDomainInput, struct{}](reg, primary)

	remove := bloemStorefrontOp(reg, http.MethodDelete, "/organizations/{id}/domains/{host}", "removeBloemPlatformOrganizationDomain",
		"Unregister a domain from an organization.", http.StatusNoContent, map[int]string{404: "not_found: no such organization, or it has no such domain."})
	registerBloemChiDocument[BloemTenantDomainInput, struct{}](reg, remove)

	get := bloemStorefrontOp(reg, http.MethodGet, "/organizations/{id}/branding", "getBloemPlatformOrganizationBranding",
		"Read an organization's branding.", http.StatusOK, map[int]string{404: notFound, 409: defaultOrg})
	registerBloemChiDocument[BloemTenantDomainsPathInput, BloemTenantBrandingOutput](reg, get)

	update := bloemStorefrontOp(reg, http.MethodPut, "/organizations/{id}/branding", "updateBloemPlatformOrganizationBranding",
		"Change an organization's branding.", http.StatusOK, map[int]string{
			400: "invalid_json: the body is not valid JSON.", 404: notFound, 409: defaultOrg,
			422: "validation: invalid branding fields.",
		})
	registerBloemChiDocument[BloemTenantBrandingUpdateInput, BloemTenantBrandingOutput](reg, update)

	upload := bloemStorefrontOp(reg, http.MethodPut, "/organizations/{id}/branding/assets/{kind}", "uploadBloemPlatformOrganizationBrandingAsset",
		"Upload an organization's branding image.", http.StatusOK, map[int]string{
			400: "bad_request: an unknown kind, a malformed form, or an unsupported image.",
			404: notFound, 409: defaultOrg, 413: "too_large: the image exceeds the kind's limit.",
			503: "unavailable: asset storage is not configured.",
		})
	registerBloemChiDocument[BloemOrganizationBrandingAssetInput, BloemTenantBrandingAssetOutput](reg, upload)

	deleteAsset := bloemStorefrontOp(reg, http.MethodDelete, "/organizations/{id}/branding/assets/{kind}", "deleteBloemPlatformOrganizationBrandingAsset",
		"Remove an organization's branding image.", http.StatusNoContent, map[int]string{
			400: "bad_request: an unknown kind.", 404: notFound, 409: defaultOrg,
		})
	registerBloemChiDocument[BloemTenantBrandingAssetPathInput, struct{}](reg, deleteAsset)
}
