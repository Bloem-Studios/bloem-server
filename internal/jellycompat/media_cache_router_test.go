package jellycompat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/config"
)

// Media routes are authorized by request headers or a play session, and their
// URLs can name no viewer, so a shared cache must never store their responses.
func TestMediaRoutesAreNotSharedCacheable(t *testing.T) {
	cfg, err := config.LoadFromDB(map[string]string{})
	if err != nil {
		t.Fatalf("LoadFromDB: %v", err)
	}
	sessions := NewSessionStore(cfg.JellyfinCompat.SessionTTL, fixedNow)
	if err := sessions.Put(Session{Token: "compat-tok", StreamAppUserID: 7}); err != nil {
		t.Fatal(err)
	}
	router := NewRouter(Dependencies{Config: cfg, SessionStore: sessions})
	for _, tc := range []struct{ name, path, token string }{
		{"direct play with header token", "/Videos/no-such-item/stream.mkv?Static=true&MediaSourceId=src9", "compat-tok"},
		{"direct play refused", "/Videos/no-such-item/stream.mkv?Static=true&MediaSourceId=src9", ""},
		{"hls segment", "/Videos/no-such-item/hls/pl/0.mp4?PlaySessionId=ps1", "compat-tok"},
		{"download", "/Items/no-such-item/Download", "compat-tok"},
		{"theme audio", "/Audio/no-such-item/stream.mp3", "compat-tok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.token != "" {
				req.Header.Set("X-Emby-Token", tc.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			cc := rec.Header().Get("Cache-Control")
			if !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") || strings.Contains(cc, "public") {
				t.Errorf("status %d Cache-Control = %q, want private, no-store", rec.Code, cc)
			}
			got := varyFields(rec.Header())
			for _, field := range []string{"authorization", "x-emby-authorization", "x-emby-token", "x-mediabrowser-token"} {
				if !got[field] {
					t.Errorf("Vary = %q, want it to name %q", rec.Header().Values("Vary"), field)
				}
			}
		})
	}
}
