package api

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/watchtogether"
)

// Every watch-together route a guest reaches, and the socket ticket, go
// through the organization check once Bloem's v2 wiring has run.
func TestBloemWatchTogetherRoutesCarryTheOrganizationCheck(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://unused@127.0.0.1:1/unused_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	silo := &handlers.WatchTogetherHandler{Service: &watchtogether.Service{}}
	v2deps := apiv2.Dependencies{
		WatchTogetherJoin: silo, WatchTogetherRoomRead: silo, WatchTogetherSuggestions: silo,
		WatchTogetherSuggestionCreate: silo, WatchTogetherSuggestionDelete: silo, WatchTogetherSuggestionPromote: silo,
		WatchTogetherSourceFallback: silo, WatchTogetherMemberState: silo, WatchTogetherPicker: silo,
		WatchTogetherSocket: &handlers.WatchTogetherSocketV2{},
	}
	wireBloemWatchTogetherOrganization(&v2deps, Dependencies{DB: pool})
	for name, service := range map[string]any{
		"join": v2deps.WatchTogetherJoin, "read": v2deps.WatchTogetherRoomRead, "suggestions": v2deps.WatchTogetherSuggestions,
		"create": v2deps.WatchTogetherSuggestionCreate, "delete": v2deps.WatchTogetherSuggestionDelete, "promote": v2deps.WatchTogetherSuggestionPromote,
		"fallback": v2deps.WatchTogetherSourceFallback, "member state": v2deps.WatchTogetherMemberState, "picker": v2deps.WatchTogetherPicker,
	} {
		if _, ok := service.(*handlers.BloemWatchTogetherOrganization); !ok {
			t.Errorf("%s is %T, want the organization check", name, service)
		}
	}
	if _, ok := v2deps.WatchTogetherSocket.(*handlers.BloemWatchTogetherOrganizationSocket); !ok {
		t.Errorf("socket is %T, want the organization check", v2deps.WatchTogetherSocket)
	}
}
