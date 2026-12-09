package livetv

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// FFmpeg must never get a tuner URL: it resolves names, follows redirects and
// opens playlist entries itself, outside the Live TV dial check. The bridge
// opens the tuner with the guarded client and pipes the body in.
func TestHLSBridgePipesTunerStreamToFFmpeg(t *testing.T) {
	allowLoopbackMediaFetch(t)
	root := t.TempDir()
	ffmpeg := writeFakeFFmpeg(t, root, fakeFFmpegRecordingArgs)
	bridge := NewHLSBridge(HLSBridgeOptions{Root: root, FFmpegPath: ffmpeg})
	source := fakeTunerURL("/auto/v4.1")

	id, _, err := bridge.StartLiveStream(t.Context(), LiveStreamRequest{ChannelID: "ch1", SourceURL: source})
	if err != nil {
		t.Fatalf("StartLiveStream: %v", err)
	}
	t.Cleanup(func() { _ = bridge.StopLiveStream(t.Context(), id) })

	args := readBridgeFFmpegArgs(t, root, id)
	if strings.Contains(args, source) || strings.Contains(args, "http") {
		t.Fatalf("ffmpeg was handed a network input: %s", args)
	}
	if !strings.Contains(args, "-protocol_whitelist pipe -f mpegts -i pipe:0") {
		t.Fatalf("ffmpeg input is not the guarded pipe: %s", args)
	}
}

const fakeFFmpegRecordArgsToOutput = `#!/bin/sh
out=""
for arg in "$@"; do out="$arg"; done
mkdir -p "$(dirname "$out")"
echo "$@" > "$out.args"
printf 'tsdata' > "$out"
while true; do sleep 1; done
`

func TestRecorderPipesTunerStreamToFFmpeg(t *testing.T) {
	allowLoopbackMediaFetch(t)
	root := t.TempDir()
	ffmpeg := writeFakeFFmpeg(t, root, fakeFFmpegRecordArgsToOutput)
	source := fakeTunerURL("/auto/v5.1")

	store := newMemoryStore()
	store.tuners["t1"] = Tuner{ID: "t1", Type: TunerTypeHDHomeRun, DeviceID: "d1", TunerCount: 1, Status: "ready"}
	store.channels["ch1"] = Channel{ID: "ch1", TunerID: "t1", Number: "5.1", Enabled: true, StreamURL: source}
	svc := NewServiceWithStore(store)
	now := time.Now().UTC().Truncate(time.Second)
	svc.now = func() time.Time { return now }
	dvr := filepath.Join(root, "dvr")
	rec := NewRecorder(svc, dvr, ffmpeg)
	svc.SetRecorder(rec)
	t.Cleanup(func() { _ = rec.Close(t.Context()) })
	if _, err := store.CreateRecording(t.Context(), &Recording{
		ID: "rec-pipe", ChannelID: "ch1", Title: "News", Status: "scheduled",
		Start: now.Add(-time.Minute), Stop: now.Add(2 * time.Minute), UserID: 1, ProfileID: "p",
	}); err != nil {
		t.Fatalf("CreateRecording: %v", err)
	}
	if started, _, _, err := svc.ProcessRecordings(t.Context()); err != nil || started != 1 {
		t.Fatalf("ProcessRecordings started=%d err=%v", started, err)
	}

	var args string
	deadline := time.Now().Add(5 * time.Second)
	for args == "" {
		_ = filepath.WalkDir(dvr, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".args") {
				if data, readErr := os.ReadFile(path); readErr == nil {
					args = string(data)
				}
			}
			return nil
		})
		if args == "" && time.Now().After(deadline) {
			t.Fatal("recorder ffmpeg never ran")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(args, source) || !strings.Contains(args, "-protocol_whitelist pipe -f mpegts -i pipe:0") {
		t.Fatalf("recorder ffmpeg input is not the guarded pipe: %s", args)
	}
}

// A refusal is read from the tuner's own answer to the guarded open.
func TestHLSBridgeReportsTunerRefusalFromOpen(t *testing.T) {
	allowLoopbackMediaFetch(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set(hdhomerunErrorHeader, "807 No Video Data")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	root := t.TempDir()
	bridge := NewHLSBridge(HLSBridgeOptions{Root: root, FFmpegPath: writeFakeFFmpeg(t, root, fakeFFmpegRecordingArgs)})

	_, _, err := bridge.StartLiveStream(t.Context(), LiveStreamRequest{ChannelID: "ch1", SourceURL: srv.URL + "/auto/v1"})
	if !errors.Is(err, ErrNoSignal) {
		t.Fatalf("StartLiveStream = %v, want ErrNoSignal", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("tuner asked %d times, want once", got)
	}
}

// The post-failure probe must use the guarded client even when none is given,
// so it cannot fetch loopback and hand the target's header back to a viewer.
func TestDescribeTunerRefusalNeverUsesAnUnguardedClient(t *testing.T) {
	var hits atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set(hdhomerunErrorHeader, "LOOPBACK-SECRET")
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(sink.Close)

	err := DescribeTunerRefusal(t.Context(), nil, sink.URL+"/auto/v1")
	if hits.Load() != 0 {
		t.Fatal("refusal probe reached a loopback address")
	}
	if err != nil && strings.Contains(err.Error(), "LOOPBACK-SECRET") {
		t.Fatalf("refusal probe returned the loopback target's header: %v", err)
	}
	if NewHLSBridge(HLSBridgeOptions{Root: t.TempDir()}).httpClient == nil {
		t.Fatal("bridge has no guarded refusal client")
	}
}
