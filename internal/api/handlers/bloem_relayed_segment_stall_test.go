package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/Silo-Server/silo-server/internal/nodepool"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// stallingNode is a transcode node whose segment wait saw its encoder stall
// (stalled) or produce (healthy), answering as playback.ReportStalledInput
// makes a real node answer.
func stallingNode(t *testing.T, stalled bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/transcode/"+rehomeTestTransport+"/segment/") {
			http.NotFound(w, r)
			return
		}
		if stalled {
			w.Header().Set(playback.StalledInputHeader, "1")
			http.Error(w, "segment not found", http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, "segment")
	}))
	t.Cleanup(server.Close)
	return server
}

// relayedStallFixture relays a session playing the signal fixture's file to
// a transcode node.
func relayedStallFixture(t *testing.T, stalled bool) (*signalFixture, *rehomeFixture) {
	t.Helper()
	fx := newSignalFixture(t)
	node := stallingNode(t, stalled)
	f := newRehomeFixture(t, []*nodepool.Node{pooledNode(1, node.URL)}, "ffmpeg")
	fx.file.ID = f.session.MediaFileID
	SetPlaybackFileLookup(failureSignalFiles{file: fx.file})
	return fx, f
}

// A transcode node keeps no trouble state: the core that relays its segment
// hears the stall on the response, corroborates it against the session's file
// and keeps the header from the client.
func TestRelayedNodeSegmentStallIsAFileSignal(t *testing.T) {
	fx, f := relayedStallFixture(t, true)
	fx.readErr = syscall.EIO

	rr := f.segment("seg_00003.ts")
	fx.settle()
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want the node's 404", rr.Code)
	}
	if rr.Header().Get(playback.StalledInputHeader) != "" {
		t.Fatal("the node's stall header reached the client")
	}
	if fx.reads.Load() != 1 {
		t.Fatalf("corroborating reads = %d, want 1", fx.reads.Load())
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one session's stall is one failure")
	}
	// The same session's next stall is the same report.
	f.segment("seg_00004.ts")
	fx.settle()
	if fx.reads.Load() != 1 || fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatalf("reads = %d, in trouble = %v: one session reports a stall once", fx.reads.Load(), fx.tracker.FileInTrouble(fx.file.ID))
	}
	// A second session's stall, corroborated again, puts the file in trouble.
	bloemSegmentWaitTimeout(t.Context(), "another-session", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if !fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("two sessions' stalls of an unreadable file must put it in trouble")
	}
}

// A segment the node served without a stall reports nothing.
func TestRelayedNodeSegmentWithoutStallIsNoSignal(t *testing.T) {
	fx, f := relayedStallFixture(t, false)
	fx.readErr = syscall.EIO
	rr := f.segment("seg_00003.ts")
	fx.settle()
	if rr.Code != http.StatusOK || fx.reads.Load() != 0 {
		t.Fatalf("status = %d, reads = %d; a served segment must read nothing", rr.Code, fx.reads.Load())
	}
}
