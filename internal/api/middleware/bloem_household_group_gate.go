package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/auth"
)

// HouseholdGroupsDiffer reports whether any of the account's household
// profiles sits in a different access group than the account
// (access.HouseholdProfileGroupsDiffer).
type HouseholdGroupsDiffer func(ctx context.Context, accountID int) (bool, error)

// BloemHouseholdGroupGate runs in front of Silo's household profile gate
// (HouseholdProfileGate.Require) and closes the same profile-less path for
// Bloem's access groups. Silo's gate counts a profile as limited only for a
// PIN, a maturity limit or a library limit. In Bloem a request without
// X-Profile-Id resolves through the account's access group while a profile
// resolves through its own, and an organization administrator restricts a
// member by moving the member's profiles to a narrower group. When any
// profile's group differs from the account's, a request that leaves out
// X-Profile-Id answers the same 400 as Silo's gate. API keys keep their
// profile-less access, as in Silo's gate. Without a lookup the gate fails
// closed.
func BloemHouseholdGroupGate(differ HouseholdGroupsDiffer, silo func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		inner := silo(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := GetClaims(r.Context())
			if r.Header.Get("X-Profile-Id") != "" || claims == nil || claims.TokenType == auth.TokenTypeAPIKey {
				// A named profile resolves through its own group; a missing
				// claim is Silo's gate's 401 to write.
				inner.ServeHTTP(w, r)
				return
			}
			if differ == nil {
				writeInternalError(w, "Failed to resolve viewer access")
				return
			}
			differs, err := differ(r.Context(), claims.UserID)
			if err != nil {
				slog.ErrorContext(r.Context(), "household group gate: comparing profile groups", "component", "api", "user_id", claims.UserID, "error", err)
				writeInternalError(w, "Failed to resolve viewer access")
				return
			}
			if differs {
				writeProfileHeaderRequired(w)
				return
			}
			inner.ServeHTTP(w, r)
		})
	}
}
