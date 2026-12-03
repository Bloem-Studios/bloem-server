package playback

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestOpenSegmentWithRecovery_WaitTimeoutNotesSegmentTimeoutOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		var gotID int
		var gotPath string
		var calls int
		SegmentWaitTimeoutHook = func(_ context.Context, id int, path string) {
			calls++
			gotID, gotPath = id, path
		}
		defer func() { SegmentWaitTimeoutHook = nil }()
		session := &TranscodeSession{
			outputDir: dir,
			running:   true,
			opts: TranscodeOpts{
				SessionID:       "sess-timeout-hook",
				OutputDir:       dir,
				InputPath:       "/media/movie.mkv",
				MediaFileID:     41,
				SegmentDuration: 2,
			},
		}
		_, err := OpenSegmentWithRecovery(context.Background(), session, "seg_00000.ts", SegmentRecoveryOptions{
			SessionID: "sess-timeout-hook",
			Component: "api",
		})
		if !errors.Is(err, ErrSegmentNotFound) {
			t.Fatalf("err = %v, want ErrSegmentNotFound", err)
		}
		if calls != 1 || gotID != 41 || gotPath != "/media/movie.mkv" {
			t.Fatalf("hook calls=%d id=%d path=%q, want one call for file 41", calls, gotID, gotPath)
		}
	})
}
