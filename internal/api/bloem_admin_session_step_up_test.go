package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

type stepUpStores struct {
	userstore.UserStoreProvider
	profiles []userstore.Profile
}

func (s stepUpStores) ForUser(context.Context, int) (userstore.UserStore, error) {
	return stepUpStore{profiles: s.profiles}, nil
}

type stepUpStore struct {
	userstore.UserStore
	profiles []userstore.Profile
}

func (s stepUpStore) ListProfiles(context.Context) ([]userstore.Profile, error) {
	return s.profiles, nil
}

func (s stepUpStore) GetProfile(_ context.Context, id string) (*userstore.Profile, error) {
	for i := range s.profiles {
		if s.profiles[i].ID == id {
			profile := s.profiles[i]
			return &profile, nil
		}
	}
	return nil, nil
}

// Opening an administrative context takes the account's primary profile, with
// its PIN proof for this login session when it has a PIN, or no profile only
// while no household profile is PIN-protected or limited. A household member
// on the shared session who cannot unlock the primary profile gets nothing.
func TestBloemAdminContextStepUpRequiresVerifiedPrimaryProfile(t *testing.T) {
	tokens := access.NewProfileTokenService("step-up-test-secret", time.Hour)
	claims := &auth.Claims{UserID: 42, SessionID: "login-1"}
	primary := userstore.Profile{ID: "primary", IsPrimary: true}
	lockedPrimary := userstore.Profile{ID: "primary", IsPrimary: true, PINHash: "hash", PINRevision: 2}
	child := userstore.Profile{ID: "child"}
	mint := func(sessionID string, revision int64) string {
		token, _, err := tokens.Mint(access.ProfileTokenClaims{UserID: 42, SessionID: sessionID, ProfileID: "primary", PINRevision: revision})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	for _, tc := range []struct {
		name       string
		profiles   []userstore.Profile
		profileID  string
		token      string
		allowed    bool
		unverified bool
	}{
		{name: "no profile, open household", profiles: []userstore.Profile{primary, child}, allowed: true},
		{name: "no profile, PIN-protected primary", profiles: []userstore.Profile{lockedPrimary, child}},
		{name: "non-primary profile", profiles: []userstore.Profile{lockedPrimary, child}, profileID: "child"},
		{name: "non-primary profile, open household", profiles: []userstore.Profile{primary, child}, profileID: "child"},
		{name: "unknown profile", profiles: []userstore.Profile{primary}, profileID: "ghost"},
		{name: "primary without PIN", profiles: []userstore.Profile{primary, child}, profileID: "primary", allowed: true},
		{name: "locked primary without proof", profiles: []userstore.Profile{lockedPrimary, child}, profileID: "primary", unverified: true},
		{name: "locked primary, proof from another session", profiles: []userstore.Profile{lockedPrimary}, profileID: "primary", token: mint("login-2", 2), unverified: true},
		{name: "locked primary, proof for an old PIN", profiles: []userstore.Profile{lockedPrimary}, profileID: "primary", token: mint("login-1", 1), unverified: true},
		{name: "locked primary with proof", profiles: []userstore.Profile{lockedPrimary, child}, profileID: "primary", token: mint("login-1", 2), allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stepUp := newBloemAdminContextStepUp(stepUpStores{profiles: tc.profiles}, tokens)
			allowed, err := stepUp(context.Background(), claims, tc.profileID, tc.token)
			if tc.unverified {
				if !errors.Is(err, access.ErrProfileUnverified) || allowed {
					t.Fatalf("allowed=%v err=%v, want ErrProfileUnverified", allowed, err)
				}
				return
			}
			if err != nil || allowed != tc.allowed {
				t.Fatalf("allowed=%v err=%v, want allowed=%v", allowed, err, tc.allowed)
			}
		})
	}
}

func TestBloemAdminContextStepUpNeedsStoreAndSecret(t *testing.T) {
	if bloemAdminContextStepUp(Dependencies{}) != nil {
		t.Fatal("step-up without a profile store must be nil so the exchange refuses")
	}
}
