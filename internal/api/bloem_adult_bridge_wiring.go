package api

import (
	"context"
	"errors"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/adultbridge"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type adultBridgeOrgChecker struct {
	tenants *tenancy.Store
}

func (c adultBridgeOrgChecker) OrganizationExists(ctx context.Context, orgID uuid.UUID) (bool, error) {
	if c.tenants == nil {
		return false, nil
	}
	_, err := c.tenants.GetOrganization(ctx, orgID)
	if errors.Is(err, tenancy.ErrOrganizationNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// adultBridgeTenantStanding is the tenant resolver the bridge re-checks a live
// subject's organization and membership with. Without a tenant store it is
// nil, and the bridge fails closed.
func adultBridgeTenantStanding(tenants *tenancy.Store) handlers.BloemAdultBridgeTenantStanding {
	if tenants == nil {
		return nil
	}
	return tenancy.NewResolver(tenants)
}

func newBloemAdultBridgeHandler(deps Dependencies, tenants *tenancy.Store) *handlers.BloemAdultBridgeHandler {
	if deps.DB == nil {
		return nil
	}
	cfg := adultbridge.LoadConfigFromEnv()
	var profiles handlers.BloemAdultBridgeProfileLoader
	if deps.UserStoreProvider != nil {
		profiles = handlers.NewUserStoreProfileLoader(deps.UserStoreProvider)
	}
	var profileTokens access.ProfileTokenValidator
	if deps.Config != nil && deps.Config.Auth.JWTSecret != "" {
		profileTokens = access.NewProfileTokenService(deps.Config.Auth.JWTSecret, 0)
	}
	return handlers.NewBloemAdultBridgeHandler(handlers.BloemAdultBridgeDeps{
		Config:        cfg,
		Store:         adultbridge.NewPGStore(deps.DB),
		Users:         auth.NewUserRepository(deps.DB),
		Profiles:      profiles,
		Policy:        handlers.NewGroupPolicyAdultResolver(access.NewTenantGroupStore(deps.DB)),
		ProfileTokens: profileTokens,
		Organizations: adultBridgeOrgChecker{tenants: tenants},
		Tenants:       adultBridgeTenantStanding(tenants),
	})
}

func mountBloemAdultBridge(r chi.Router, h *handlers.BloemAdultBridgeHandler, client bloemClientSurface) {
	if h == nil {
		return
	}
	if client.auth != nil && client.tenant != nil && client.viewer != nil {
		r.Group(func(r chi.Router) {
			r.Use(client.auth.RequireAuth)
			r.Use(client.tenant.ResolveNative)
			if client.rateLimit != nil {
				r.Use(client.rateLimit.Handler)
			}
			r.Use(client.viewer.RequireViewerAccess)
			r.Use(apimw.RequireProfile)
			r.Get("/adult/capability", h.HandleCapability)
			r.Put("/adult/profile-access", h.HandleUpdateProfileAccess)
			r.Post("/adult/launch", h.HandleLaunch)
		})
	}
	r.Post("/adult/internal/exchange", h.HandleInternalExchange)
	r.Post("/adult/internal/introspect", h.HandleInternalIntrospect)
	r.Post("/adult/internal/revoke", h.HandleInternalRevoke)
}
