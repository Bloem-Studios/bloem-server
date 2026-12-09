package api

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// bloemAdminContextStepUp is the acting-as-primary-profile decision the
// administrative context exchange applies before minting a Platform or
// Organization context. It is Silo's acting-admin rule (the declared profile
// must be the primary profile, or no profile while no household profile is
// PIN-protected or limited) without the admin-role check, which the exchange
// replaces with platform or organization authority, plus the PIN proof that
// Silo's viewer gate checks before its acting-admin gate: a PIN-protected
// primary profile must present an X-Profile-Token bound to this login
// session. All household members share the login session, so without this a
// member who cannot unlock the primary profile could still open the
// account's administrative contexts.
//
// Nil without a profile store or a signing secret; the exchange then refuses.
func bloemAdminContextStepUp(deps Dependencies) handlers.AdminContextProfileStepUp {
	if deps.UserStoreProvider == nil || deps.Config == nil || deps.Config.Auth.JWTSecret == "" {
		return nil
	}
	return newBloemAdminContextStepUp(deps.UserStoreProvider, access.NewProfileTokenService(deps.Config.Auth.JWTSecret, 0))
}

func newBloemAdminContextStepUp(stores userstore.UserStoreProvider, tokens access.ProfileTokenValidator) handlers.AdminContextProfileStepUp {
	return func(ctx context.Context, claims *auth.Claims, profileID, profileToken string) (bool, error) {
		if claims == nil || claims.UserID <= 0 {
			return false, nil
		}
		store, err := stores.ForUser(ctx, claims.UserID)
		if err != nil {
			return false, err
		}
		if profileID == "" {
			profiles, err := store.ListProfiles(ctx)
			if err != nil {
				return false, err
			}
			return !access.HouseholdRequiresProfile(profiles), nil
		}
		profile, err := store.GetProfile(ctx, profileID)
		if err != nil {
			return false, err
		}
		if profile == nil || !profile.IsPrimary {
			return false, nil
		}
		if profile.PINHash != "" {
			if err := access.CheckProfileToken(tokens, profileToken, claims.UserID, claims.SessionID, profile); err != nil {
				return false, access.ErrProfileUnverified
			}
		}
		return true, nil
	}
}
