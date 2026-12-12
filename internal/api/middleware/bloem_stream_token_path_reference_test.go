package middleware

import (
	"testing"
	"time"
)

// Silo's path-reference HLS routes (getPlaybackManifestByReference and
// getPlaybackSegmentByReference) carry the plan's stream reference once, as the
// {st} path segment, and new HLS plans use them by default. Bloem's stream-token
// gate has to accept that form as it accepts the query form, or a path-form
// playback falls past it to Silo's reference check alone and loses Bloem's
// delivery path (and, for the preview account, free play).
func TestStreamTokenAuthAuthorizesPathReferenceHLS(t *testing.T) {
	session := "sess-path"
	token := signStreamToken(t, session, time.Hour)
	for _, target := range []string{
		"/api/v2/playback/transcode/" + session + "/st/" + token + "/master.m3u8",
		"/api/v2/playback/transcode/" + session + "/st/" + token + "/segment/seg-00001.m4s",
		"/playback/transcode/" + session + "/st/" + token + "/master.m3u8",
	} {
		if !serveWithStreamTokenAuth(t, testStreamSecret, target) {
			t.Errorf("path-reference delivery %q was not authorized by its own session's token", target)
		}
	}
}

func TestStreamTokenAuthRejectsPathReferenceForAnotherSession(t *testing.T) {
	token := signStreamToken(t, "sess-a", time.Hour)
	if serveWithStreamTokenAuth(t, testStreamSecret, "/api/v2/playback/transcode/sess-b/st/"+token+"/master.m3u8") {
		t.Fatal("a token minted for sess-a authorized path-reference delivery of sess-b")
	}
}

func TestStreamTokenDeliverySessionParsesPathReference(t *testing.T) {
	for target, want := range map[string]string{
		"/api/v2/playback/transcode/abc/st/tok/master.m3u8":       "abc",
		"/api/v2/playback/transcode/abc/st/tok/segment/seg-1.m4s": "abc",
		"/playback/transcode/abc/st/tok/master.m3u8":              "abc",
		// The reference is one path segment, and the hygiene rules still hold.
		"/api/v2/playback/transcode/abc/st//master.m3u8":         "",
		"/api/v2/playback/transcode/abc/st/tok":                  "",
		"/api/v2/playback/transcode/abc/st/tok/":                 "",
		"/api/v2/playback/transcode/abc/st/tok/segment/a/b":      "",
		"/api/v2/playback/transcode/abc/st/tok/segment/..":       "",
		"/api/v2/playback/transcode/abc/st/a/b/master.m3u8":      "",
		"/api/v2/playback/transcode/abc/st/tok/st/x/master.m3u8": "",
	} {
		got, ok := streamTokenDeliverySession(target)
		if want == "" {
			if ok {
				t.Errorf("streamTokenDeliverySession(%q) matched %q, want no match", target, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("streamTokenDeliverySession(%q) = %q, %v; want %q", target, got, ok, want)
		}
	}
}
