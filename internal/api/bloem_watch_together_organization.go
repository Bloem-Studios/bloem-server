package api

import (
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// wireBloemWatchTogetherOrganization binds watch-together rooms to their
// host's organization on the v2 listener
// (handlers.BloemWatchTogetherOrganization). It runs after Silo's router has
// assigned its handler, and replaces every route a non-host reaches.
func wireBloemWatchTogetherOrganization(v2deps *apiv2.Dependencies, deps Dependencies) {
	silo, ok := v2deps.WatchTogetherJoin.(*handlers.WatchTogetherHandler)
	if !ok || deps.DB == nil {
		return
	}
	bound := handlers.NewBloemWatchTogetherOrganization(silo, tenancy.NewStore(deps.DB))
	if bound == nil {
		return
	}
	v2deps.WatchTogetherJoin = bound
	v2deps.WatchTogetherRoomRead = bound
	v2deps.WatchTogetherSuggestions = bound
	v2deps.WatchTogetherSuggestionCreate = bound
	v2deps.WatchTogetherSuggestionDelete = bound
	v2deps.WatchTogetherSuggestionPromote = bound
	v2deps.WatchTogetherSourceFallback = bound
	if v2deps.WatchTogetherMemberState != nil {
		v2deps.WatchTogetherMemberState = bound
	}
	if v2deps.WatchTogetherPicker != nil {
		v2deps.WatchTogetherPicker = bound
	}
	if v2deps.WatchTogetherSocket != nil {
		v2deps.WatchTogetherSocket = bound.WrapSocket(v2deps.WatchTogetherSocket)
	}
}
