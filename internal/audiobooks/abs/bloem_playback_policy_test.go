package abs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

// oneFileStore serves one audiobook with one audio file.
type oneFileStore struct {
	stubMediaStore
	file *models.MediaFile
}

func (s *oneFileStore) GetMediaFiles(_ context.Context, contentID string, _ catalog.AccessFilter) ([]*models.MediaFile, error) {
	if contentID != "book" {
		return nil, nil
	}
	return []*models.MediaFile{s.file}, nil
}

func newPlaybackPolicyHandler(t *testing.T, playbackDenied bool) *Handler {
	t.Helper()
	path := filepath.Join(t.TempDir(), "part.mp3")
	if err := os.WriteFile(path, []byte("AUDIO-BYTES"), 0o600); err != nil {
		t.Fatal(err)
	}
	filter := catalog.AccessFilter{AllowedLibraryIDs: []int{7}}
	filter.PlaybackDenied = playbackDenied
	filter.DownloadDenied = playbackDenied
	sess := ABSPlaybackSession{ID: "sess-1", UserID: "1", ProfileID: "p1", ContentID: "book", StartedAt: time.Now()}
	sessions := &fakePlaybackSessionStore{}
	_ = sessions.InsertPlaybackSession(context.Background(), sess)
	h := New(Dependencies{
		MediaStore: &oneFileStore{
			stubMediaStore: stubMediaStore{known: map[string]*models.MediaItem{"book": nil}},
			file:           &models.MediaFile{ID: 9, MediaFolderID: 7, FilePath: path},
		},
		AccessResolver:       newFakeOwnerResolver().set("1", "p1", filter),
		PlaybackSessionStore: sessions,
	})
	t.Cleanup(h.Close)
	return h
}

// A principal whose policy turns playback off (a browse-only plan) gets no
// audio from any ABS route: the bare and ranged file streams, HEAD, the play
// start and the session id's public track all refuse with 403.
func TestBloemABSPlaybackDeniedRefusesAudio(t *testing.T) {
	fileParams := map[string]string{"libraryItemId": "book", "ino": "0"}
	for _, tc := range []struct {
		name   string
		method string
		path   string
	}{
		{"file GET", http.MethodGet, "/api/items/book/file/0"},
		{"file HEAD", http.MethodHead, "/abs/api/items/book/file/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPlaybackPolicyHandler(t, true)
			rec := dispatchABSWithParams(tc.method, tc.path, fileParams, nil, "1", "p1", h.handleFileStream)
			if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "AUDIO-BYTES") {
				t.Fatalf("status = %d body=%q, want 403 with no audio", rec.Code, rec.Body.String())
			}
			// Control: the same principal with playback on streams the file.
			h = newPlaybackPolicyHandler(t, false)
			rec = dispatchABSWithParams(tc.method, tc.path, fileParams, nil, "1", "p1", h.handleFileStream)
			if rec.Code != http.StatusOK {
				t.Fatalf("control status = %d, want 200", rec.Code)
			}
		})
	}

	t.Run("play start", func(t *testing.T) {
		h := newPlaybackPolicyHandler(t, true)
		rec := dispatchABSWithParams(http.MethodPost, "/api/items/book/play", map[string]string{"libraryItemId": "book"}, []byte(`{}`), "1", "p1", h.handlePlayStart)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d body=%q, want 403", rec.Code, rec.Body.String())
		}
	})

	t.Run("public session track", func(t *testing.T) {
		do := func(h *Handler) *httptest.ResponseRecorder {
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("sid", "sess-1")
			rctx.URLParams.Add("idx", "1")
			req := httptest.NewRequest(http.MethodGet, "/public/session/sess-1/track/1", nil)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
			rec := httptest.NewRecorder()
			h.handlePublicTrack(rec, req)
			return rec
		}
		if rec := do(newPlaybackPolicyHandler(t, true)); rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d body=%q, want 403", rec.Code, rec.Body.String())
		}
		if rec := do(newPlaybackPolicyHandler(t, false)); rec.Code != http.StatusOK {
			t.Fatalf("control status = %d, want 200", rec.Code)
		}
	})
}

// The /download variants keep the download rules: the playback refusal leaves
// them alone.
func TestBloemPlaybackRefusedLeavesDownloadToDownloadRules(t *testing.T) {
	var denied catalog.AccessFilter
	denied.PlaybackDenied = true
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/items/book/file/0/download", nil)
	if bloemPlaybackRefused(rec, req, denied) {
		t.Fatal("refused a /download path; it belongs to the download rules")
	}
}
