package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/previewcontext"
	"github.com/Silo-Server/silo-server/internal/streamtoken"
)

// servePathReference is serve for Silo's path-reference HLS routes, which carry
// the stream token as the {st} path segment instead of the st query parameter.
// pathFor builds the delivery path from the token.
func (f *freePlayStreamFixture) servePathReference(account int, sid string, pathFor func(token string) string) (*httptest.ResponseRecorder, streamTokenSeen) {
	f.t.Helper()
	token, err := streamtoken.Sign(streamtoken.Claims{SessionID: sid, UserID: account, PlayMethod: "transcode"}, freePlayStreamSecret, time.Hour)
	if err != nil {
		f.t.Fatal(err)
	}
	var got streamTokenSeen
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.called, got.authorized = true, apimw.IsStreamTokenAuthorized(r.Context())
		got.grant, _ = previewcontext.FreePlayGrant(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	w := httptest.NewRecorder()
	f.wrap(next).ServeHTTP(w, httptest.NewRequest(http.MethodGet, pathFor(token), nil))
	return w, got
}

// New HLS plans use Silo's path-reference routes by default, so free play has
// to meter them exactly as it meters the query form: the preview account's
// playlist passes without a charge, its segment charges the grant, and a token
// for another session is refused.
func TestFreePlayStreamTokensMeterPathReferenceHLS(t *testing.T) {
	f := newFreePlayStreamFixture(t)
	base := func(session string) func(string) func(string) string {
		return func(tail string) func(string) string {
			return func(token string) string {
				return "/api/v2/playback/transcode/" + session + "/st/" + token + "/" + tail
			}
		}
	}
	if w, got := f.servePathReference(f.guest, "play-live", base("play-live")("master.m3u8")); w.Code != http.StatusNoContent || !got.authorized || got.grant != f.live {
		t.Fatalf("path-reference playlist: %d %+v", w.Code, got)
	}
	if f.delivered(f.live) {
		t.Fatal("a path-reference playlist fetch charged the meter")
	}
	if w, got := f.servePathReference(f.guest, "play-live", base("play-live")("segment/seg_00001.m4s")); w.Code != http.StatusNoContent || got.grant != f.live {
		t.Fatalf("path-reference segment: %d %+v", w.Code, got)
	}
	if !f.delivered(f.live) {
		t.Fatal("a path-reference segment did not reach the meter")
	}
	if w, got := f.servePathReference(f.guest, "play-live", base("play-other")("segment/seg_00001.m4s")); w.Code != http.StatusForbidden || got.called {
		t.Fatalf("path-reference token for another session: %d called=%v", w.Code, got.called)
	}
}

func TestFreePlayDeliveryPathParsesPathReference(t *testing.T) {
	for path, want := range map[string]freePlayDeliveryKind{
		"/api/v2/playback/transcode/s1/st/tok/master.m3u8":       freePlayPlaylist,
		"/api/v2/playback/transcode/s1/st/tok/segment/seg_1.m4s": freePlaySegment,
		"/api/v2/playback/transcode/s1/st//master.m3u8":          freePlayNotDelivery,
		"/api/v2/playback/transcode/s1/st/a/b/master.m3u8":       freePlayNotDelivery,
		"/api/v2/playback/transcode/s1/st/tok/segment/a/b":       freePlayNotDelivery,
		"/api/v2/playback/transcode/s1/st/tok/st/x/master.m3u8":  freePlayNotDelivery,
	} {
		session, kind := freePlayDeliveryPath(path)
		if kind != want || (want != freePlayNotDelivery && session != "s1") || (want == freePlayNotDelivery && strings.TrimSpace(session) != "") {
			t.Errorf("freePlayDeliveryPath(%q) = %q, %v; want s1, %v", path, session, kind, want)
		}
	}
}
