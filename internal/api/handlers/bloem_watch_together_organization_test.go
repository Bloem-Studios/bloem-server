package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	evt "github.com/Silo-Server/silo-server/internal/events"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/watchtogether"
)

var (
	wtOrgA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	wtOrgB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
)

// The room "r" is hosted by account 1, an active member of A only.
type wtFakeRooms struct{}

func (wtFakeRooms) JoinRoom(_ context.Context, input watchtogether.JoinInput) (*watchtogether.Room, error) {
	if input.Code != "CODE" {
		return nil, watchtogether.ErrRoomNotFound
	}
	return &watchtogether.Room{ID: "r", HostUserID: 1}, nil
}

func (wtFakeRooms) GetRoom(_ context.Context, id string) (*watchtogether.Room, error) {
	if id != "r" {
		return nil, watchtogether.ErrRoomNotFound
	}
	return &watchtogether.Room{ID: "r", HostUserID: 1}, nil
}

type wtFakeMemberships map[uuid.UUID]tenancy.MembershipStatus

func (f wtFakeMemberships) GetMembership(_ context.Context, accountID int, organizationID uuid.UUID) (tenancy.Membership, error) {
	status, ok := f[organizationID]
	if accountID != 1 || !ok {
		return tenancy.Membership{}, tenancy.ErrMembershipNotFound
	}
	return tenancy.Membership{AccountID: accountID, OrganizationID: organizationID, Status: status}, nil
}

type wtFakeSocket struct{ minted int }

func (s *wtFakeSocket) MintRoomSocket(context.Context, string, string, evt.SocketIdentity) (string, time.Time, error) {
	s.minted++
	return "ticket", time.Now(), nil
}
func (s *wtFakeSocket) ServeHTTP(http.ResponseWriter, *http.Request) {}

func wtActingIn(org uuid.UUID) context.Context {
	return tenancy.WithContext(context.Background(), tenancy.Context{AccountID: 2, OrganizationID: org})
}

// An account acting in another organization finds the room missing on every
// route a guest reaches, before Silo's handler issues any proof or ticket.
func TestBloemWatchTogetherRoomsStayInTheHostsOrganization(t *testing.T) {
	h := newBloemWatchTogetherOrganization(&WatchTogetherHandler{}, wtFakeRooms{}, wtFakeMemberships{wtOrgA: tenancy.MembershipActive, wtOrgB: tenancy.MembershipSuspended})
	socket := &wtFakeSocket{}
	wrapped := h.WrapSocket(socket)
	join := watchtogether.JoinInput{Code: "CODE"}

	for name, ctx := range map[string]context.Context{
		"other organization":   wtActingIn(uuid.New()),
		"suspended host":       wtActingIn(wtOrgB),
		"no tenant on the ctx": context.Background(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := h.JoinWatchTogetherRoom(ctx, 2, "p", join); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("join = %v, want ErrRoomNotFound", err)
			}
			if _, _, err := h.ReadWatchTogetherRoom(ctx, "r", 2, "p", "proof"); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("read = %v, want ErrRoomNotFound", err)
			}
			if _, _, err := h.ListSuggestionPage(ctx, "r", 2, "p", 10, nil); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("suggestions = %v, want ErrRoomNotFound", err)
			}
			if _, err := h.CreateRoomSuggestion(ctx, "r", "s", 2, "p", watchtogether.CreateSuggestionInput{}); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("create suggestion = %v, want ErrRoomNotFound", err)
			}
			if err := h.SetSuggestionVote(ctx, "r", "s", 2, "p", true); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("vote = %v, want ErrRoomNotFound", err)
			}
			if _, _, err := wrapped.MintRoomSocket(ctx, "r", "proof", evt.SocketIdentity{UserID: 2}); !errors.Is(err, watchtogether.ErrRoomNotFound) {
				t.Errorf("socket mint = %v, want ErrRoomNotFound", err)
			}
		})
	}
	if socket.minted != 0 {
		t.Fatalf("minted %d tickets for refused callers", socket.minted)
	}

	// The host's organization reaches Silo's handler (unconfigured here, so 503).
	ctx := wtActingIn(wtOrgA)
	var api *APIError
	if _, _, err := h.JoinWatchTogetherRoom(ctx, 2, "p", join); !errors.As(err, &api) || api.Status != http.StatusServiceUnavailable {
		t.Errorf("same-organization join = %v, want Silo's handler", err)
	}
	if _, _, err := h.ReadWatchTogetherRoom(ctx, "r", 2, "p", "proof"); !errors.As(err, &api) || api.Status != http.StatusServiceUnavailable {
		t.Errorf("same-organization read = %v, want Silo's handler", err)
	}
	if _, _, err := wrapped.MintRoomSocket(ctx, "r", "proof", evt.SocketIdentity{UserID: 2}); err != nil || socket.minted != 1 {
		t.Errorf("same-organization socket mint = %v (minted %d)", err, socket.minted)
	}
}
