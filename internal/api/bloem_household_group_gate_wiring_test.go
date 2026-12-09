package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

type openHouseholdStores struct{ userstore.UserStoreProvider }

func (openHouseholdStores) ForUser(context.Context, int) (userstore.UserStore, error) {
	return openHouseholdStore{}, nil
}

type openHouseholdStore struct{ userstore.UserStore }

func (openHouseholdStore) ListProfiles(context.Context) ([]userstore.Profile, error) {
	return []userstore.Profile{{ID: "primary", IsPrimary: true}}, nil
}

// wireBloemV2 puts Bloem's access-group check in front of Silo's household
// gate. Silo's gate alone passes this open household; with the Bloem gate in
// the chain the profile-group lookup runs first, and against an unreachable
// database it fails closed.
func TestWireBloemV2WrapsHouseholdProfileGate(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/unreachable?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	v2deps := apiv2.Dependencies{HouseholdProfile: apimw.NewHouseholdProfileGate(openHouseholdStores{}).Require}

	serve := func(gate func(http.Handler) http.Handler) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/watch/x", nil)
		req = req.WithContext(apimw.SetClaims(req.Context(), &auth.Claims{UserID: 7, SessionID: "login-1"}))
		rec := httptest.NewRecorder()
		gate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
		return rec.Code
	}
	if got := serve(v2deps.HouseholdProfile); got != http.StatusNoContent {
		t.Fatalf("Silo's gate alone = %d, want 204", got)
	}
	wireBloemV2(&v2deps, Dependencies{DB: pool}, nil, nil)
	if got := serve(v2deps.HouseholdProfile); got != http.StatusInternalServerError {
		t.Fatalf("wired gate = %d, want 500 from the Bloem group lookup", got)
	}
}
