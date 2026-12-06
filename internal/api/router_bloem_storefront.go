package api

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// bloemPlatformStorefrontHandlers are the platform-administration handlers a
// storefront drives with its API key. Each nil handler leaves its routes
// unmounted.
type bloemPlatformStorefrontHandlers struct {
	Tenants       *handlers.AdminTenantsHandler
	TenantMembers *handlers.AdminTenantMembersHandler
	Accounts      *handlers.AdminHandler
	Announcements *handlers.AdminAnnouncementsHandler
	Promotions    *handlers.AdminPromotionsHandler
	Ambience      *handlers.AmbienceHandler
	// Domains serves an organization's domains and branding.
	Domains *handlers.BloemOrganizationDomainsHandler
	// PublicAmbience serves the deployment-wide seasonal packs without a
	// credential, for the signed-out seasonal layer.
	PublicAmbience *handlers.BloemPublicAmbienceHandler
	// ServeAmbienceAssets mounts the public artwork route; it needs the
	// ambience registry itself, not only a handler that answers 503.
	ServeAmbienceAssets bool
	DB                  *pgxpool.Pool
	// PushRelay registers the server with Bloem's push relay again.
	PushRelay *handlers.BloemPushRelayHandler
}

// newBloemPlatformStorefrontHandlers builds them from the same pieces as
// Silo's admin routes, so the native routes behave alike.
func newBloemPlatformStorefrontHandlers(deps Dependencies, admin *handlers.AdminHandler, promotions *handlers.AdminPromotionsHandler, ambience *handlers.AmbienceHandler) bloemPlatformStorefrontHandlers {
	out := bloemPlatformStorefrontHandlers{Accounts: admin, Promotions: promotions, Ambience: ambience,
		ServeAmbienceAssets: deps.Ambience != nil, DB: deps.DB}
	if deps.Ambience != nil {
		out.PublicAmbience = handlers.NewBloemPublicAmbienceHandler(deps.Ambience)
	} else {
		out.PublicAmbience = handlers.NewBloemPublicAmbienceHandler(nil)
	}
	if deps.Notifications != nil {
		out.Announcements = handlers.NewAdminAnnouncementsHandler(deps.Notifications)
		out.PushRelay = handlers.NewBloemPushRelayHandler(deps.Notifications.BloemAdminPush())
	}
	if deps.OrganizationDomainStore != nil && deps.OrganizationDomains != nil {
		out.Domains = handlers.NewBloemOrganizationDomainsHandler(deps.OrganizationDomainStore, deps.OrganizationDomains, deps.BrandingService)
	}
	if deps.DB != nil && admin != nil {
		out.Tenants, out.TenantMembers = newBloemTenantAdminHandlers(deps, auth.NewUserRepository(deps.DB), admin, tenancy.NewStore(deps.DB))
	}
	return out
}

// mountBloemPlatformStorefront serves, under /api/bloem/v2/admin/platform, the
// platform administration that a storefront (Bloem HQ) needs: reseller
// organizations (tenants) and their members, creating and updating an account
// on a plan, an account's profiles, devices and sign-in sessions,
// announcements, campaigns, seasonal packs and the server's registration
// with Bloem's push relay. Each
// route takes a Platform administrative context or an enabled administrator's
// unscoped API key. The handlers are Silo's own admin handlers, which its
// retired v1 admin routes used.
//
// It also serves uploaded seasonal artwork publicly at /ambience/assets/{ref},
// and the active deployment-wide packs at /ambience/public.
func mountBloemPlatformStorefront(r chi.Router, h bloemPlatformStorefrontHandlers, authMW *apimw.AuthMiddleware, adminMW *apimw.AdminContextMiddleware) {
	if h.Ambience != nil && h.ServeAmbienceAssets {
		r.Get("/ambience/assets/{ref}", h.Ambience.HandleServeAsset)
	}
	if h.PublicAmbience != nil {
		r.Get("/ambience/public", h.PublicAmbience.HandleGet)
	}
	if authMW == nil || adminMW == nil {
		return
	}
	r.Group(func(r chi.Router) {
		// Named as the route inventory recognizes it (internal/routeinventory).
		eitherPlatformCredential := bloemEitherPlatformCredential(authMW, adminMW)
		r.Use(eitherPlatformCredential)
		r.Use(handlers.RequireBloemPlatformAdmin(h.DB))

		if tenants := h.Tenants; tenants != nil {
			r.Get("/admin/platform/tenants", tenants.HandleList)
			r.Post("/admin/platform/tenants", tenants.HandleCreate)
			r.Get("/admin/platform/tenants/{id}", tenants.HandleGet)
			r.Delete("/admin/platform/tenants/{id}", tenants.HandleDelete)
			r.Patch("/admin/platform/tenants/{id}/limits", tenants.HandleUpdateLimits)
			r.Patch("/admin/platform/organizations/{id}/limits", tenants.HandleUpdateLimits)
			r.Post("/admin/platform/tenants/{id}/freeze", tenants.HandleFreeze)
			r.Post("/admin/platform/tenants/{id}/thaw", tenants.HandleThaw)
		}
		if members := h.TenantMembers; members != nil {
			r.Get("/admin/platform/tenants/{tenant_id}/members", members.HandleList)
			r.Post("/admin/platform/tenants/{tenant_id}/members", members.HandleCreate)
			r.Get("/admin/platform/tenants/{tenant_id}/members/{user_id}", members.HandleGet)
			r.Put("/admin/platform/tenants/{tenant_id}/members/{user_id}", members.HandleUpdate)
			r.Delete("/admin/platform/tenants/{tenant_id}/members/{user_id}", members.HandleDelete)
			r.Post("/admin/platform/tenants/{tenant_id}/members/{user_id}/suspend", members.HandleSuspend)
			r.Post("/admin/platform/tenants/{tenant_id}/members/{user_id}/resume", members.HandleResume)
			r.Post("/admin/platform/tenants/{tenant_id}/members/{user_id}/reset-password", members.HandleResetPassword)
			r.Get("/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles", members.HandleListProfiles)
			r.Post("/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles", members.HandleCreateProfile)
			r.Put("/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}", members.HandleUpdateProfile)
			r.Delete("/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}", members.HandleDeleteProfile)
			r.Get("/admin/platform/tenants/{tenant_id}/members/{user_id}/devices", members.HandleListDevices)
			r.Delete("/admin/platform/tenants/{tenant_id}/members/{user_id}/devices/{device_id}", members.HandleDeleteDevice)
			r.Get("/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions", members.HandleListAuthSessions)
			r.Delete("/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions/{session_id}", members.HandleRevokeAuthSession)
			r.Delete("/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions", members.HandleRevokeAllAuthSessions)
		}
		if accounts := h.Accounts; accounts != nil {
			// Create and update on a plan, on top of Silo's account service
			// (the one behind /api/v2/admin/users, which takes no plan).
			r.Post("/admin/platform/accounts", accounts.HandleBloemPlatformAccountCreate)
			r.Put("/admin/platform/accounts/{account_id}", accounts.HandleBloemPlatformAccountUpdate)
			r.Post("/admin/platform/accounts/{account_id}/logins", accounts.HandleBloemPlatformHouseholdLoginCreate)
			r.Get("/admin/platform/accounts/{account_id}/logins", accounts.HandleBloemPlatformHouseholdLoginList)
			r.Put("/admin/platform/accounts/{account_id}/household-pool", accounts.HandleBloemPlatformHouseholdPoolPut)
			r.Get("/admin/platform/accounts/{account_id}/household-pool", accounts.HandleBloemPlatformHouseholdPoolGet)
			r.Delete("/admin/platform/accounts/{account_id}/household-pool", accounts.HandleBloemPlatformHouseholdPoolDelete)
			r.Put("/admin/platform/accounts/{account_id}/household-login-cap", accounts.HandleBloemPlatformHouseholdLoginCapPut)
			r.Get("/admin/platform/accounts/{account_id}/household-login-cap", accounts.HandleBloemPlatformHouseholdLoginCapGet)
			r.Delete("/admin/platform/accounts/{account_id}/household-login-cap", accounts.HandleBloemPlatformHouseholdLoginCapDelete)
			r.Post("/admin/platform/accounts/{account_id}/logins/move-profile", accounts.HandleBloemPlatformHouseholdLoginMoveProfile)
			r.Post("/admin/platform/accounts/{account_id}/logins/{login_id}/move-to-main", accounts.HandleBloemPlatformHouseholdLoginMoveToMain)
			r.Get("/admin/platform/accounts/{account_id}/profiles", handlers.BloemPlatformAccountResource(accounts.HandleListUserProfiles))
			r.Post("/admin/platform/accounts/{account_id}/profiles", handlers.BloemPlatformAccountResource(accounts.HandleCreateUserProfile))
			r.Put("/admin/platform/accounts/{account_id}/profiles/{profile_id}", handlers.BloemPlatformAccountResource(accounts.HandleUpdateUserProfile))
			r.Delete("/admin/platform/accounts/{account_id}/profiles/{profile_id}", handlers.BloemPlatformAccountResource(accounts.HandleDeleteUserProfile))
			r.Get("/admin/platform/accounts/{account_id}/devices", handlers.BloemPlatformAccountResource(accounts.HandleListUserDevices))
			r.Delete("/admin/platform/accounts/{account_id}/devices/{device_id}", handlers.BloemPlatformAccountResource(accounts.HandleDeleteUserDevice))
			r.Get("/admin/platform/accounts/{account_id}/auth-sessions", handlers.BloemPlatformAccountResource(accounts.HandleListUserAuthSessions))
			r.Delete("/admin/platform/accounts/{account_id}/auth-sessions/{session_id}", handlers.BloemPlatformAccountResource(accounts.HandleRevokeUserAuthSession))
			r.Delete("/admin/platform/accounts/{account_id}/auth-sessions", handlers.BloemPlatformAccountResource(accounts.HandleRevokeAllUserAuthSessions))
		}
		if announcements := h.Announcements; announcements != nil {
			r.Get("/admin/platform/announcements", announcements.HandleList)
			r.Post("/admin/platform/announcements", announcements.HandleCreate)
			r.Delete("/admin/platform/announcements/{id}", announcements.HandleDelete)
		}
		if relay := h.PushRelay; relay != nil {
			// Bloem's relay, for the Bloem Admin app; Silo's push settings
			// keep Silo's relay (docs/architecture/bloem-push-relays.md).
			r.Post("/admin/platform/notifications/push/relay/register", relay.HandleRegister)
		}
		if promotion := h.Promotions; promotion != nil {
			r.Route("/admin/platform/promotions", func(r chi.Router) {
				r.Get("/", promotion.HandleList)
				r.Post("/", promotion.HandleCreate)
				r.Put("/{id}", promotion.HandleUpdate)
				r.Delete("/{id}", promotion.HandleDelete)
			})
		}
		if ambience := h.Ambience; ambience != nil {
			r.Route("/admin/platform/ambience", func(r chi.Router) {
				r.Get("/", ambience.HandleList)
				r.Post("/", ambience.HandleCreate)
				r.Put("/{id}", ambience.HandleUpdate)
				r.Delete("/{id}", ambience.HandleDelete)
				// Before the {id} pattern, as in the legacy registry.
				r.Post("/assets", ambience.HandleUploadAsset)
				r.Post("/{id}/assets", ambience.HandleAttachAsset)
			})
		}
		if domains := h.Domains; domains != nil {
			r.Get("/admin/platform/tenants/{id}/domains", domains.HandleListDomains)
			r.Post("/admin/platform/tenants/{id}/domains", domains.HandleAddDomain)
			r.Put("/admin/platform/tenants/{id}/domains/{host}/primary", domains.HandleSetPrimaryDomain)
			r.Delete("/admin/platform/tenants/{id}/domains/{host}", domains.HandleRemoveDomain)
			r.Get("/admin/platform/tenants/{id}/branding", domains.HandleGetBranding)
			r.Put("/admin/platform/tenants/{id}/branding", domains.HandleUpdateBranding)
			r.Put("/admin/platform/tenants/{id}/branding/assets/{kind}", domains.HandleUploadBrandingAsset)
			r.Delete("/admin/platform/tenants/{id}/branding/assets/{kind}", domains.HandleDeleteBrandingAsset)
			r.Get("/admin/platform/organizations/{id}/domains", domains.HandleListDomains)
			r.Post("/admin/platform/organizations/{id}/domains", domains.HandleAddDomain)
			r.Put("/admin/platform/organizations/{id}/domains/{host}/primary", domains.HandleSetPrimaryDomain)
			r.Delete("/admin/platform/organizations/{id}/domains/{host}", domains.HandleRemoveDomain)
			r.Get("/admin/platform/organizations/{id}/branding", domains.HandleGetBranding)
			r.Put("/admin/platform/organizations/{id}/branding", domains.HandleUpdateBranding)
			r.Put("/admin/platform/organizations/{id}/branding/assets/{kind}", domains.HandleUploadBrandingAsset)
			r.Delete("/admin/platform/organizations/{id}/branding/assets/{kind}", domains.HandleDeleteBrandingAsset)
		}
	})
}
