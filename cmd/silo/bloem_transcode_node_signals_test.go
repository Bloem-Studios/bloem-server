package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/transcodenode"
)

// A transcode node's segment request reaches its handler with a context that
// can carry the stall report (playback.ReportStalledInput); other modes serve
// the request they were given.
func TestBloemStandaloneHandlerWrapsOnlyTranscodeNodes(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		wrapped bool
	}{{transcodenode.Mode, true}, {serverModeProxy, false}} {
		sent := httptest.NewRequest(http.MethodGet, "/transcode/t/segment/seg_00001.ts", nil)
		var seen *http.Request
		handler := bloemStandaloneHandler(tc.mode, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r }))
		handler.ServeHTTP(httptest.NewRecorder(), sent)
		if (seen != sent) != tc.wrapped {
			t.Fatalf("mode %q: segment request rewrapped = %v, want %v", tc.mode, seen != sent, tc.wrapped)
		}
	}
}
