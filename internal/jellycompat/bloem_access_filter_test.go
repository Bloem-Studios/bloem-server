package jellycompat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/themesongs"
)

func TestBloemScopeAccessFilterCarriesTransportDenials(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		resolver               *stubScopeResolver
		wantPlayback, wantDown bool
	}{
		{"browse-only", &stubScopeResolver{scope: access.Scope{AllowedLibraryIDs: []int{3}}}, true, true},
		{"playback without downloads", &stubScopeResolver{scope: access.Scope{PlaybackAllowed: true}}, false, true},
		{"member", &stubScopeResolver{scope: access.Scope{PlaybackAllowed: true, DownloadAllowed: true}}, false, false},
		{"unresolvable", &stubScopeResolver{err: errors.New("tenant suspended")}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filter := NewBloemScopeAccessFilter(tc.resolver)(context.Background(), 7, "p1")
			if filter.PlaybackDenied != tc.wantPlayback || filter.DownloadDenied != tc.wantDown {
				t.Fatalf("denials = %+v, want playback=%v download=%v", filter.BloemTransportDenials, tc.wantPlayback, tc.wantDown)
			}
		})
	}
}

// A playback-denied (browse-only) viewer gets no theme audio and no trickplay
// from the Jellyfin listener: each door answers 403 before it looks anything
// up or writes a byte.
func TestBloemCompatThemeAudioAndTrickplayRefusePlaybackDenied(t *testing.T) {
	browseOnly := NewBloemScopeAccessFilter(&stubScopeResolver{scope: access.Scope{}})
	member := NewBloemScopeAccessFilter(&stubScopeResolver{scope: access.Scope{PlaybackAllowed: true, DownloadAllowed: true}})
	withSession := func(r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), compatSessionKey, &Session{Token: "token-1", StreamAppUserID: 1, ProfileID: "profile"}))
	}

	t.Run("theme audio", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "theme.mp3")
		if err := os.WriteFile(path, []byte("THEMEBYTES"), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		store := &compatThemeFixture{file: themesongs.File{Song: themesongs.Song{ID: "7", Title: "Theme", Container: "mp3"}, AudioCodec: "mp3", OwnerPath: dir, Path: path, Size: info.Size(), Modified: info.ModTime().Truncate(time.Microsecond)}}
		themeID := NewResourceIDCodec().EncodeIntID(EncodedIDThemeSong, 7)
		for _, route := range []string{"/Audio/{itemId}/stream", "/Audio/{itemId}/stream.{container}", "/Audio/{itemId}/universal"} {
			for _, tc := range []struct {
				filter AccessFilterResolver
				want   int
			}{{browseOnly, http.StatusForbidden}, {member, http.StatusOK}} {
				h := &ItemsHandler{codec: NewResourceIDCodec(), mapper: &mapper{}, themeSongs: store, accessFilter: tc.filter}
				router := chi.NewRouter()
				router.Get(route, h.HandleThemeAudio)
				target := strings.NewReplacer("{itemId}", themeID, "{container}", "mp3").Replace(route)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, withSession(httptest.NewRequest(http.MethodGet, target, nil)))
				if rec.Code != tc.want {
					t.Fatalf("%s: status = %d body=%q, want %d", target, rec.Code, rec.Body.String(), tc.want)
				}
				if tc.want == http.StatusForbidden && strings.Contains(rec.Body.String(), "THEMEBYTES") {
					t.Fatalf("%s: refused response carries theme bytes", target)
				}
			}
		}
	})

	t.Run("trickplay", func(t *testing.T) {
		handler, _ := newTwoVersionPlaybackInfoHandler(t)
		handler.Trickplay = versionedTrickplaySheets{}
		handler.playbackStore = NewPlaybackSessionStore(time.Hour, time.Now)
		router := negotiatedTrickplayRouter(handler)
		itemID := handler.codec.EncodeStringID(EncodedIDItem, "movie-1")
		sourceID := handler.codec.EncodeIntID(EncodedIDMediaSource, 42)
		for _, path := range []string{
			"/Videos/" + itemID + "/Trickplay/300/0.jpg?MediaSourceId=" + sourceID,
			"/Videos/" + itemID + "/Trickplay/300/tiles.m3u8?MediaSourceId=" + sourceID,
		} {
			handler.accessFilter = browseOnly
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: status = %d body=%q, want 403", path, rec.Code, rec.Body.String())
			}
		}
		// Control: a member gets the sheet.
		handler.accessFilter = member
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/Videos/"+itemID+"/Trickplay/300/0.jpg?MediaSourceId="+sourceID, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("member sheet status = %d body=%q, want 200", rec.Code, rec.Body.String())
		}
	})
}
