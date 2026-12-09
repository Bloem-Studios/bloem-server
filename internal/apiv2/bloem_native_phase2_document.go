package apiv2

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
)

// BloemPlatformOrgLibrariesOutput wraps the platform libraries list for an organization.
type BloemPlatformOrgLibrariesOutput struct {
	Libraries []resourcetenancy.PlatformLibraryGrant `json:"libraries"`
}

func registerBloemPhase2Document(reg *Registry) {
	registerBloemAdminSessionLifecycleDocument(reg)
	registerBloemPlatformOrgLibrariesDocument(reg)
	registerBloemAdultBridgeDocument(reg)
}

// bloemAdminSessionStepUpDescription is the acting-as-primary-profile rule the
// exchange and its refresh apply (handlers.AdminContextProfileStepUp).
const bloemAdminSessionStepUpDescription = "The request must act as the account's primary profile: X-Profile-Id names it, with an X-Profile-Token bound to this login session when it has a PIN. A request without X-Profile-Id is accepted only while no profile on the account has a PIN or a limit."

// bloemDocumentAdminSessionProfile declares the profile headers the exchange
// and its refresh read.
func bloemDocumentAdminSessionProfile(op *huma.Operation) {
	op.Parameters = append(op.Parameters,
		&huma.Param{Name: "X-Profile-Id", In: "header", Description: "The account's primary profile. Optional only while no profile on the account has a PIN or a limit.", Schema: &huma.Schema{Type: "string"}},
		&huma.Param{Name: "X-Profile-Token", In: "header", Description: "The primary profile's PIN verification token for this login session; required when that profile has a PIN.", Schema: &huma.Schema{Type: "string"}},
	)
}

func registerBloemAdminSessionLifecycleDocument(reg *Registry) {
	{
		op := bloemAdminDocumentOp(reg, http.MethodPost, "/admin/session/refresh", "refreshBloemAdminSession",
			"Refresh an active scoped administrative context token.", "bloemAdminLoginSession", http.StatusOK)
		op.Description = "Revalidates the active login session, membership, organization status, and live authority, then issues a fresh domain-separated administrative context token. " + bloemAdminSessionStepUpDescription
		bloemDocumentAdminSessionProfile(&op)
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: scope or organization_id could not be resolved.",
			403: "impersonation_forbidden, session_purpose_forbidden, organization_suspended, or insufficient authority; forbidden: the request does not act as the account's primary profile; profile_unverified: the primary profile has a PIN and X-Profile-Token is missing or invalid for this login session.",
			404: "not_found: the target organization or support access is unavailable.",
		})
		registerBloemChiDocument[bloemJSONInput[BloemAdminSessionRequest], bloemJSONOutput[BloemAdminSessionResponse]](reg, op)
	}
	{
		op := bloemAdminDocumentOp(reg, http.MethodDelete, "/admin/session", "deleteBloemAdminSession",
			"Clear the caller's administrative context session cookie.", "bloemAdminLoginSession", http.StatusNoContent)
		op.Description = "Clears the bloem_admin_session cookie with Cache-Control: no-store. Rejects impersonated and remote-playback sessions."
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			403: "impersonation_forbidden or session_purpose_forbidden.",
		})
		registerBloemChiDocument[struct{}, struct{}](reg, op)
	}
}

func registerBloemPlatformOrgLibrariesDocument(reg *Registry) {
	{
		op := bloemAdminDocumentOp(reg, http.MethodGet, "/admin/platform/organizations/{id}/libraries", "listBloemPlatformOrganizationLibraries",
			"List platform libraries and their grant status for an organization.", "bloemPlatformContext", http.StatusOK)
		op.Description = bloemPlatformAuthorityDescription + " Returns only platform-owned libraries; private organization libraries are excluded."
		registerBloemChiDocument[struct{}, bloemJSONOutput[BloemPlatformOrgLibrariesOutput]](reg, op)
	}
	{
		op := bloemAdminDocumentOp(reg, http.MethodPut, "/admin/platform/organizations/{id}/libraries/{folder_id}", "grantBloemPlatformOrganizationLibrary",
			"Grant a platform-owned library to an organization.", "bloemPlatformContext", http.StatusOK)
		op.Description = bloemPlatformAuthorityDescription + " Idempotently creates or reactivates the organization entitlement and bumps policy_revision."
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: folder_id is not a positive integer or is not a platform library.",
		})
		registerBloemChiDocument[struct{}, bloemJSONOutput[resourcetenancy.PlatformLibraryGrantResult]](reg, op)
	}
	{
		op := bloemAdminDocumentOp(reg, http.MethodDelete, "/admin/platform/organizations/{id}/libraries/{folder_id}", "revokeBloemPlatformOrganizationLibrary",
			"Revoke a platform-owned library from an organization.", "bloemPlatformContext", http.StatusOK)
		op.Description = bloemPlatformAuthorityDescription + " Idempotently revokes the entitlement, prunes the folder from organization-scoped access groups and overrides, and bumps policy_revision."
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: folder_id is not a positive integer or is not a platform library.",
		})
		registerBloemChiDocument[struct{}, bloemJSONOutput[resourcetenancy.PlatformLibraryRevokeResult]](reg, op)
	}
}

func registerBloemAdultBridgeDocument(reg *Registry) {
	registerBloemAdultBridgeAdminAndClient(reg)
	registerBloemAdultBridgeInternal(reg)
}

func registerBloemAdultBridgeAdminAndClient(reg *Registry) {
	{
		op := bloemAdminDocumentOp(reg, http.MethodGet, "/admin/platform/organizations/{id}/adult-entitlement", "getBloemPlatformOrganizationAdultEntitlement",
			"Read whether an organization is entitled to the federated adult bridge.", "bloemPlatformContext", http.StatusOK)
		registerBloemChiDocument[struct{}, bloemJSONOutput[handlers.BloemAdultOrgEntitlementResponse]](reg, op)
	}
	{
		op := bloemAdminDocumentOp(reg, http.MethodPut, "/admin/platform/organizations/{id}/adult-entitlement", "setBloemPlatformOrganizationAdultEntitlement",
			"Enable or disable an organization's federated adult bridge entitlement.", "bloemPlatformContext", http.StatusOK)
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultOrgEntitlementRequest], bloemJSONOutput[handlers.BloemAdultOrgEntitlementResponse]](reg, op)
	}
	{
		op := bloemClientDocumentOp(reg, http.MethodGet, "/adult/capability", "getBloemAdultCapability", "adult",
			"Check whether the selected viewer profile may access the federated adult sidecar.", http.StatusOK)
		registerBloemChiDocument[struct{}, bloemJSONOutput[handlers.BloemAdultCapabilityResponse]](reg, op)
	}
	{
		op := bloemClientDocumentOp(reg, http.MethodPut, "/adult/profile-access", "updateBloemAdultProfileAccess", "adult",
			"Update the selected viewer profile's opt-in and age confirmation for the federated adult sidecar.", http.StatusOK)
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultProfileAccessRequest], bloemJSONOutput[handlers.BloemAdultProfileAccessResponse]](reg, op)
	}
	{
		op := bloemClientDocumentOp(reg, http.MethodPost, "/adult/launch", "launchBloemAdultBridge", "adult",
			"Verify interactive PIN proof and mint a short-lived single-use federated adult launch URL.", http.StatusOK)
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultLaunchRequest], bloemJSONOutput[handlers.BloemAdultLaunchResponse]](reg, op)
	}
}

func registerBloemAdultBridgeInternal(reg *Registry) {
	bridgeSecretHeader := &huma.Param{
		Name:        "X-Bloem-Adult-Bridge-Secret",
		In:          "header",
		Required:    true,
		Description: "Shared server-to-server bridge secret verified in constant time.",
		Schema:      &huma.Schema{Type: "string"},
	}
	{
		op := bloemChiDocumentOp(reg, http.MethodPost, "/adult/internal/exchange", "exchangeBloemAdultBridgeTicket", "adult",
			"Exchange a single-use federated launch ticket for a verified viewer identity.", "", http.StatusOK)
		op.Parameters = append(op.Parameters, bridgeSecretHeader)
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: malformed JSON or blank ticket.",
			401: "unauthorized: bridge secret missing/invalid or ticket unknown/expired.",
			503: "adult_bridge_unavailable: bridge is not configured.",
		})
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultInternalExchangeRequest], bloemJSONOutput[handlers.BloemAdultInternalExchangeResponse]](reg, op)
	}
	{
		op := bloemChiDocumentOp(reg, http.MethodPost, "/adult/internal/introspect", "introspectBloemAdultBridgeSession", "adult",
			"Live four-tier authorization and unlocked_rev check for an active federated adult session.", "", http.StatusOK)
		op.Parameters = append(op.Parameters, bridgeSecretHeader)
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: malformed JSON or missing subject fields.",
			401: "unauthorized: bridge secret missing or invalid.",
			503: "adult_bridge_unavailable: bridge is not configured.",
		})
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultInternalIntrospectRequest], bloemJSONOutput[handlers.BloemAdultInternalIntrospectResponse]](reg, op)
	}
	{
		op := bloemChiDocumentOp(reg, http.MethodPost, "/adult/internal/revoke", "revokeBloemAdultBridgeSession", "adult",
			"Bump unlocked_rev for a viewer profile to immediately revoke federated adult sessions.", "", http.StatusOK)
		op.Parameters = append(op.Parameters, bridgeSecretHeader)
		bloemDocumentErrors[BloemNativeError](reg, &op, map[int]string{
			400: "invalid_request: malformed JSON or missing subject fields.",
			401: "unauthorized: bridge secret missing or invalid.",
			503: "adult_bridge_unavailable: bridge is not configured.",
		})
		registerBloemChiDocument[bloemJSONInput[handlers.BloemAdultInternalRevokeRequest], bloemJSONOutput[handlers.BloemAdultInternalRevokeResponse]](reg, op)
	}
}
