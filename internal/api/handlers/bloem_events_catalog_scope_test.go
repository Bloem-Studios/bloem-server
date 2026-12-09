package handlers

// Security fix from the 2026-12-09 audit, an upstream candidate: the events
// socket delivered catalog events for every library to every connection.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/auth"
	evt "github.com/Silo-Server/silo-server/internal/events"
	"github.com/Silo-Server/silo-server/internal/notifications"
)

// A catalog event reaches a non-admin connection only when its library is in
// the connection's validated scope; administrators see every library.
func TestEventsSocketCatalogEventsFollowTheLibraryScope(t *testing.T) {
	const outside, inside = 99, 1
	tests := []struct {
		name  string
		role  string
		scope access.Scope
		want  bool // receives the events for library 99
		// wantUnnamed: receives the catalog event that names no library
		wantUnnamed bool
	}{
		{name: "restricted to library 1", role: "user", scope: access.Scope{UserID: 7, AllowedLibraryIDs: []int{inside}, LibrariesRestricted: true, ProfileVerified: true}},
		{name: "library 99 disabled", role: "user", scope: access.Scope{UserID: 7, DisabledLibraryIDs: []int{outside}, ProfileVerified: true}, wantUnnamed: true},
		{name: "unrestricted viewer", role: "user", scope: access.Scope{UserID: 7, ProfileVerified: true}, want: true, wantUnnamed: true},
		{name: "admin", role: "admin", scope: access.Scope{UserID: 7, AllowedLibraryIDs: []int{inside}, LibrariesRestricted: true}, want: true, wantUnnamed: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			hub := notifications.NewHub("catalog-scope-fixture", nil)
			h := &EventsSocketV2{
				Events:        NewEventsHandler(hub.EventsHub(), nil, nil, nil, nil, nil),
				Tickets:       evt.NewSocketTicketStore(nil, evt.SocketAudienceEvents),
				checkInterval: time.Minute,
			}
			h.Validate = func(ctx context.Context, proof evt.SocketIdentity) (context.Context, *auth.Claims, error) {
				return access.SetScope(ctx, test.scope), &auth.Claims{UserID: proof.UserID, Role: proof.Role, SessionID: proof.SessionID}, nil
			}
			ticket, err := h.Tickets.Mint(t.Context(), evt.SocketIdentity{UserID: 7, Role: test.role, SessionID: "session", ProfileID: "profile", AccessFingerprint: "scope", AccessExpiresAt: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(h)
			defer server.Close()
			dialer := websocket.Dialer{Subprotocols: []string{EventsSocketProtocol, eventsTicketProtocolPrefix + ticket}}
			conn, resp, err := dialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"?channels=catalog", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			defer func() { _ = resp.Body.Close() }()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			for {
				var frame map[string]json.RawMessage
				if err := conn.ReadJSON(&frame); err != nil {
					t.Fatalf("waiting for the catalog snapshot: %v", err)
				}
				if string(frame["type"]) == `"snapshot"` {
					break
				}
			}

			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(hub.PublishCatalogItemChanged(ctx, notifications.MetadataUpdateEvent{LibraryID: outside, ContentID: "movie-tmdb-949"}))
			must(hub.PublishCatalogLibraryChanged(ctx, notifications.LibraryChangeEvent{LibraryID: outside, Reason: "scan", New: 3}))
			must(hub.EventsHub().PublishJSON(ctx, evt.ChannelCatalog, "catalog.item.changed", notifications.NewCatalogItemChange(0, "unnamed", "metadata_updated"), evt.PublishOptions{}))
			must(hub.PublishMetadataUpdated(ctx, notifications.MetadataUpdateEvent{LibraryID: inside, ContentID: "sentinel"}))

			var outsideFrames, unnamedFrames int
			for {
				var frame struct {
					Type  string          `json:"type"`
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				}
				if err := conn.ReadJSON(&frame); err != nil {
					t.Fatalf("waiting for the in-scope sentinel: %v", err)
				}
				if frame.Type != "event" {
					continue
				}
				data := string(frame.Data)
				if strings.Contains(data, `"sentinel"`) {
					break
				}
				switch {
				case strings.Contains(data, `"library_id":"99"`):
					outsideFrames++
				case strings.Contains(data, `"unnamed"`):
					unnamedFrames++
				default:
					t.Fatalf("unexpected frame %s %s", frame.Event, data)
				}
			}
			if got := outsideFrames > 0; got != test.want {
				t.Fatalf("library 99 frames = %d, want delivered=%v", outsideFrames, test.want)
			}
			if test.want && outsideFrames != 5 {
				t.Fatalf("library 99 frames = %d, want all 5", outsideFrames)
			}
			if got := unnamedFrames > 0; got != test.wantUnnamed {
				t.Fatalf("library-less frames = %d, want delivered=%v", unnamedFrames, test.wantUnnamed)
			}
		})
	}
}

// A restricted scope with no library list admits nothing, and a non-admin
// connection without a validated scope gets no catalog events.
func TestCatalogEventInScopeFailsClosed(t *testing.T) {
	user := &auth.Claims{UserID: 7, Role: "user"}
	catalog := evt.Envelope{Channel: evt.ChannelCatalog, LibraryID: 1}
	if catalogEventInScope(user, access.Scope{LibrariesRestricted: true}, true, catalog) {
		t.Fatal("restricted scope without libraries admitted library 1")
	}
	if catalogEventInScope(user, access.Scope{}, false, catalog) {
		t.Fatal("connection without a scope admitted a catalog event")
	}
	if !catalogEventInScope(user, access.Scope{}, false, evt.Envelope{Channel: evt.ChannelUserState}) {
		t.Fatal("the library filter applied to a non-catalog channel")
	}
}

// The library audience survives the cross-node relay, which carries the
// envelope as JSON.
func TestEnvelopeLibraryAudienceSurvivesTheRelay(t *testing.T) {
	encoded, err := json.Marshal(evt.Envelope{Channel: evt.ChannelCatalog, Event: "catalog.item.changed", LibraryID: 99})
	if err != nil {
		t.Fatal(err)
	}
	var decoded evt.Envelope
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.LibraryID != 99 {
		t.Fatalf("relayed LibraryID = %d, want 99", decoded.LibraryID)
	}
}
