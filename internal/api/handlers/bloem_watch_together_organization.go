package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	evt "github.com/Silo-Server/silo-server/internal/events"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/watchtogether"
)

// Silo's watch-together rooms have no organization: a room code, invite token
// or room proof reaches the room from any account on the server. On a
// multi-tenant deployment that showed one organization's room (its members'
// names and profiles, its selection and suggestions) to an account in another
// organization, and let that account join it.
//
// BloemWatchTogetherOrganization binds a room to its host's organizations:
// an account acting in an organization reaches a room only when the host is
// an active member of that same organization. Otherwise the join, room read,
// suggestion, member-state, picker and source-fallback routes, and the socket
// ticket, answer as if the room did not exist (watchtogether.ErrRoomNotFound).
// The host-only routes need no check: Silo already limits them to the host.

// bloemRoomHosts resolves a room to its host. *watchtogether.Service
// satisfies it.
type bloemRoomHosts interface {
	JoinRoom(ctx context.Context, input watchtogether.JoinInput) (*watchtogether.Room, error)
	GetRoom(ctx context.Context, roomID string) (*watchtogether.Room, error)
}

// bloemRoomMemberships reads an account's membership of one organization.
// *tenancy.Store satisfies it.
type bloemRoomMemberships interface {
	GetMembership(ctx context.Context, accountID int, organizationID uuid.UUID) (tenancy.Membership, error)
}

type bloemRoomOrganizationCheck struct {
	rooms       bloemRoomHosts
	memberships bloemRoomMemberships
}

// requireHost refuses a room whose host is not an active member of the
// organization the caller acts in.
func (c bloemRoomOrganizationCheck) requireHost(ctx context.Context, room *watchtogether.Room) error {
	tenant, ok := tenancy.FromContext(ctx)
	if !ok || tenant.OrganizationID == uuid.Nil || room == nil {
		return watchtogether.ErrRoomNotFound
	}
	membership, err := c.memberships.GetMembership(ctx, room.HostUserID, tenant.OrganizationID)
	if errors.Is(err, tenancy.ErrMembershipNotFound) {
		return watchtogether.ErrRoomNotFound
	}
	if err != nil {
		return err
	}
	if membership.Status != tenancy.MembershipActive {
		return watchtogether.ErrRoomNotFound
	}
	return nil
}

func (c bloemRoomOrganizationCheck) requireRoom(ctx context.Context, roomID string) error {
	room, err := c.rooms.GetRoom(ctx, roomID)
	if err != nil {
		return err
	}
	return c.requireHost(ctx, room)
}

// BloemWatchTogetherOrganization is Silo's watch-together handler with the
// organization check in front of every route a non-host reaches.
type BloemWatchTogetherOrganization struct {
	*WatchTogetherHandler
	check bloemRoomOrganizationCheck
}

// NewBloemWatchTogetherOrganization wraps h. It returns nil when h has no
// service, so the caller keeps Silo's handler (which then answers 503).
func NewBloemWatchTogetherOrganization(h *WatchTogetherHandler, memberships bloemRoomMemberships) *BloemWatchTogetherOrganization {
	if h == nil || h.Service == nil || memberships == nil {
		return nil
	}
	return newBloemWatchTogetherOrganization(h, h.Service, memberships)
}

func newBloemWatchTogetherOrganization(h *WatchTogetherHandler, rooms bloemRoomHosts, memberships bloemRoomMemberships) *BloemWatchTogetherOrganization {
	return &BloemWatchTogetherOrganization{WatchTogetherHandler: h, check: bloemRoomOrganizationCheck{rooms: rooms, memberships: memberships}}
}

// JoinWatchTogetherRoom resolves the room, checks its host, and only then
// lets Silo's join issue the snapshot and room proof.
func (h *BloemWatchTogetherOrganization) JoinWatchTogetherRoom(ctx context.Context, user int, profile string, input watchtogether.JoinInput) (watchtogether.Snapshot, string, error) {
	room, err := h.check.rooms.JoinRoom(ctx, input)
	if err != nil {
		return watchtogether.Snapshot{}, "", err
	}
	if err := h.check.requireHost(ctx, room); err != nil {
		return watchtogether.Snapshot{}, "", err
	}
	return h.WatchTogetherHandler.JoinWatchTogetherRoom(ctx, user, profile, input)
}

func (h *BloemWatchTogetherOrganization) ReadWatchTogetherRoom(ctx context.Context, room string, user int, profile, proof string) (watchtogether.Snapshot, string, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return watchtogether.Snapshot{}, "", err
	}
	return h.WatchTogetherHandler.ReadWatchTogetherRoom(ctx, room, user, profile, proof)
}

func (h *BloemWatchTogetherOrganization) ListSuggestionPage(ctx context.Context, room string, user int, profile string, limit int, after *watchtogether.SuggestionPosition) ([]watchtogether.Suggestion, bool, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return nil, false, err
	}
	return h.WatchTogetherHandler.ListSuggestionPage(ctx, room, user, profile, limit, after)
}

func (h *BloemWatchTogetherOrganization) SetSuggestionVote(ctx context.Context, room, suggestion string, user int, profile string, vote bool) error {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return err
	}
	return h.WatchTogetherHandler.SetSuggestionVote(ctx, room, suggestion, user, profile, vote)
}

func (h *BloemWatchTogetherOrganization) CreateRoomSuggestion(ctx context.Context, room, id string, user int, profile string, input watchtogether.CreateSuggestionInput) (string, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return "", err
	}
	return h.WatchTogetherHandler.CreateRoomSuggestion(ctx, room, id, user, profile, input)
}

func (h *BloemWatchTogetherOrganization) DeleteRoomSuggestion(ctx context.Context, room, suggestion string, user int, profile string) error {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return err
	}
	return h.WatchTogetherHandler.DeleteRoomSuggestion(ctx, room, suggestion, user, profile)
}

func (h *BloemWatchTogetherOrganization) PromoteRoomSuggestion(ctx context.Context, room, id string, user int, profile string) (watchtogether.Snapshot, string, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return watchtogether.Snapshot{}, "", err
	}
	return h.WatchTogetherHandler.PromoteRoomSuggestion(ctx, room, id, user, profile)
}

func (h *BloemWatchTogetherOrganization) RoomMemberState(ctx context.Context, room string, user int, profile string, contentIDs []string, filter catalogpkg.AccessFilter) ([]watchtogether.MemberSummary, []watchtogether.ItemMemberState, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return nil, nil, err
	}
	return h.WatchTogetherHandler.RoomMemberState(ctx, room, user, profile, contentIDs, filter)
}

func (h *BloemWatchTogetherOrganization) RoomPicker(ctx context.Context, room string, user int, profile string, filter catalogpkg.AccessFilter) (watchtogether.PickerView, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return watchtogether.PickerView{}, err
	}
	return h.WatchTogetherHandler.RoomPicker(ctx, room, user, profile, filter)
}

func (h *BloemWatchTogetherOrganization) FallbackWatchTogetherSource(ctx context.Context, room string, user int, profile, proof string, input watchtogether.SourceFallbackInput) (watchtogether.Snapshot, string, error) {
	if err := h.check.requireRoom(ctx, room); err != nil {
		return watchtogether.Snapshot{}, "", err
	}
	return h.WatchTogetherHandler.FallbackWatchTogetherSource(ctx, room, user, profile, proof, input)
}

// bloemRoomSocket is the room socket the v2 listener serves.
type bloemRoomSocket interface {
	MintRoomSocket(ctx context.Context, roomID, roomToken string, identity evt.SocketIdentity) (string, time.Time, error)
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

// BloemWatchTogetherOrganizationSocket checks the room's organization before
// the socket ticket is minted; the upgrade itself spends that ticket.
type BloemWatchTogetherOrganizationSocket struct {
	bloemRoomSocket
	check bloemRoomOrganizationCheck
}

// WrapSocket puts the same organization check in front of socket's ticket
// mint.
func (h *BloemWatchTogetherOrganization) WrapSocket(socket bloemRoomSocket) *BloemWatchTogetherOrganizationSocket {
	return &BloemWatchTogetherOrganizationSocket{bloemRoomSocket: socket, check: h.check}
}

func (s *BloemWatchTogetherOrganizationSocket) MintRoomSocket(ctx context.Context, roomID, roomToken string, identity evt.SocketIdentity) (string, time.Time, error) {
	if err := s.check.requireRoom(ctx, roomID); err != nil {
		return "", time.Time{}, err
	}
	return s.bloemRoomSocket.MintRoomSocket(ctx, roomID, roomToken, identity)
}
