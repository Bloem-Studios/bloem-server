package playback

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

const timeoutTestManifest = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:2.000000,\nseg_00000.ts\n#EXTINF:2.000000,\nseg_00001.ts\n"

type timeoutReport struct {
	calls     int
	sessionID string
	id        int
	path      string
}

// stalledTimeoutSession is a running encode with a manifest whose newest
// segment was written a second ago (fresh enough to wait, stale by the end of the wait).
func stalledTimeoutSession(t *testing.T) (*TranscodeSession, string) {
	t.Helper()
	dir := t.TempDir()
	writeRecoverySegmentFile(t, dir, "stream.m3u8", timeoutTestManifest)
	writeRecoverySegmentFile(t, dir, "seg_00000.ts", "a")
	writeRecoverySegmentFile(t, dir, "seg_00001.ts", "b")
	old := time.Now().Add(-time.Second)
	for _, n := range []string{"seg_00000.ts", "seg_00001.ts"} {
		if err := os.Chtimes(filepath.Join(dir, n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	return &TranscodeSession{
		outputDir: dir,
		running:   true,
		opts: TranscodeOpts{
			SessionID: "sess-timeout-hook", OutputDir: dir, InputPath: "/media/movie.mkv",
			MediaFileID: 41, SegmentDuration: 2,
		},
	}, dir
}

func captureTimeoutReports(t *testing.T) *timeoutReport {
	t.Helper()
	got := &timeoutReport{}
	SegmentWaitTimeoutHook = func(_ context.Context, sessionID string, id int, path string) {
		got.calls++
		got.sessionID, got.id, got.path = sessionID, id, path
	}
	t.Cleanup(func() { SegmentWaitTimeoutHook = nil })
	return got
}

func TestOpenSegmentWithRecovery_StalledWaitTimeoutNotesSegmentTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := captureTimeoutReports(t)
		session, _ := stalledTimeoutSession(t)
		_, err := OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		if !errors.Is(err, ErrSegmentNotFound) {
			t.Fatalf("err = %v, want ErrSegmentNotFound", err)
		}
		if got.calls != 1 || got.id != 41 || got.path != "/media/movie.mkv" || got.sessionID != "sess-timeout-hook" {
			t.Fatalf("report = %+v, want one report for file 41", *got)
		}
	})
}

// A slow encode keeps producing: the segment is late, but the output moves.
func TestOpenSegmentWithRecovery_SlowEncodeWaitTimeoutNotesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := captureTimeoutReports(t)
		session, dir := stalledTimeoutSession(t)
		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(activeSegmentWait / 2) //nolint:forbidigo // synctest advances virtual time to model an encode that produces mid-wait
			now := time.Now()
			if err := os.Chtimes(filepath.Join(dir, "seg_00001.ts"), now, now); err != nil {
				t.Error(err)
			}
		}()
		_, err := OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		<-done
		if !errors.Is(err, ErrSegmentNotFound) {
			t.Fatalf("err = %v, want ErrSegmentNotFound", err)
		}
		if got.calls != 0 {
			t.Fatalf("a slow encode that kept producing reported %d timeouts", got.calls)
		}
	})
}

func TestOpenSegmentWithRecovery_RestartingAndStoppedWaitNotesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := captureTimeoutReports(t)
		session, _ := stalledTimeoutSession(t)
		session.running = false
		_, _ = OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		session.running = true
		session.restarting = &restartFlight{}
		_, _ = OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		if got.calls != 0 {
			t.Fatalf("a stopped or restarting encode reported %d timeouts", got.calls)
		}
	})
}

// A new generation that has produced nothing yet inherits the previous
// generation's output: its slow start is not a stalled input.
func TestOpenSegmentWithRecovery_NewGenerationSlowStartNotesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := captureTimeoutReports(t)
		session, _ := stalledTimeoutSession(t)
		session.generationStartedAt = time.Now()
		_, err := OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		if !errors.Is(err, ErrSegmentNotFound) {
			t.Fatalf("err = %v, want ErrSegmentNotFound", err)
		}
		if got.calls != 0 {
			t.Fatalf("a new generation's slow start reported %d timeouts", got.calls)
		}
	})
}

// A stall of the current generation (it produced, then stopped) still reports.
func TestOpenSegmentWithRecovery_CurrentGenerationStallNotesTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := captureTimeoutReports(t)
		session, _ := stalledTimeoutSession(t)
		session.generationStartedAt = time.Now().Add(-time.Hour)
		_, err := OpenSegmentWithRecovery(context.Background(), session, "seg_00002.ts", SegmentRecoveryOptions{SessionID: "x", Component: "api"})
		if !errors.Is(err, ErrSegmentNotFound) {
			t.Fatalf("err = %v, want ErrSegmentNotFound", err)
		}
		if got.calls != 1 {
			t.Fatalf("a current-generation stall reported %d timeouts, want 1", got.calls)
		}
	})
}
