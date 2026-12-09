package api

import (
	"github.com/jackc/pgx/v5/pgxpool"

	mediarequests "github.com/Silo-Server/silo-server/internal/requests"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
)

// ScopeBloemRequestPresence bounds a media request service's library presence
// to organizations: a viewer sees a title as available, and a request
// completes from the library, only when a library of that organization holds
// it (internal/requests/bloem_presence_scope.go).
func ScopeBloemRequestPresence(svc *mediarequests.Service, db *pgxpool.Pool) {
	if svc == nil || db == nil {
		return
	}
	svc.ScopePresenceToOrganizations(resourcetenancy.NewStore(db), db)
}
