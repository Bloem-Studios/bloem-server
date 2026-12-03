package handlers

import (
	"context"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

type failureSignalFiles struct{ file *models.MediaFile }

func (f failureSignalFiles) GetByID(_ context.Context, id int) (*models.MediaFile, error) {
	if f.file != nil && f.file.ID == id {
		return f.file, nil
	}
	return nil, nil
}

func stallReplan(requestID string) playback.ReplanRequestV3 {
	return playback.ReplanRequestV3{
		ReplanRequestID: requestID,
		Failure:         playback.FailureV3{Classification: "browser_engine_read_failed"},
	}
}

func signalRecord(sessionID string, file *models.MediaFile) *playback.AttemptRecordV3 {
	return &playback.AttemptRecordV3{SessionID: sessionID, EffectiveMediaFileID: file.ID}
}

// signalFixture adds a file that exists, a fresh signal ledger, a probe that
// finds the folder healthy, and a read seam, to the preflight fixture.
type signalFixture struct {
	*storagePreflightFixture
	file     *models.MediaFile
	readErr  error
	readHang chan struct{}
	reads    atomic.Int32
}

func newSignalFixture(t *testing.T) *signalFixture {
	t.Helper()
	base := newStoragePreflightFixture(t)
	fx := &signalFixture{storagePreflightFixture: base, file: base.playableFile(t)}
	SetPlaybackFileLookup(failureSignalFiles{file: fx.file})
	previousLedger, previousRead, previousTimeout, previousProbe := bloemSignalLedger, corroborationRead, corroborationTimeout, playbackStorageProbe
	bloemSignalLedger = &signalLedger{}
	corroborationTimeout = 20 * time.Millisecond
	playbackStorageProbe = func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: true} }
	corroborationRead = func(string, float64) error {
		fx.reads.Add(1)
		if fx.readHang != nil {
			<-fx.readHang
		}
		return fx.readErr
	}
	t.Cleanup(func() {
		if fx.readHang != nil {
			close(fx.readHang)
		}
		corroboration.wg.Wait()
		bloemSignalLedger, corroborationRead, corroborationTimeout, playbackStorageProbe = previousLedger, previousRead, previousTimeout, previousProbe
		SetPlaybackFileLookup(nil)
	})
	return fx
}

func (fx *signalFixture) settle() {
	corroboration.wg.Wait()
	bloemStorageTrouble.wait()
}

func TestTwoReportedFailuresPutFileInTrouble(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()

	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one session's report must not put the file in trouble")
	}
	if err := preflightPlaybackFile(ctx, fx.file, nil, nil); err != nil {
		t.Fatalf("preflight after one report = %v", err)
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	fx.settle()
	if !fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("two sessions' reports of an unreadable file must put it in trouble")
	}
	if err := preflightPlaybackFile(ctx, fx.file, nil, nil); !isPlaybackFileUnavailable(err) {
		t.Fatalf("preflight of a file in trouble = %v, want unavailable", err)
	}
}

func TestReportedFailureOnReadableFileIsNotTrouble(t *testing.T) {
	fx := newSignalFixture(t)
	ctx := context.Background()
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	fx.settle()
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	fx.settle()
	bloemRecordReplanFailureV3(ctx, stallReplan("r3"), signalRecord("s3", fx.file), fx.file)
	fx.settle()
	if fx.reads.Load() != 3 {
		t.Fatalf("corroborating reads = %d, want 3 (one per session)", fx.reads.Load())
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("reports of a file whose data reads fine must not put it in trouble")
	}
}

func TestHungReadCountsAsFailure(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	ctx := context.Background()
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	fx.settle()
	// The first read is still blocked: a second session's signal is dropped
	// instead of piling up another read.
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	fx.settle()
	if fx.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1 while the first is hung", fx.reads.Load())
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("a single hung read is one failure, not trouble")
	}
}

func TestOneSessionAndOneRequestCountOnce(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	record := signalRecord("s1", fx.file)
	// A client retry of one replan request, then its next fallback rung.
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), record, fx.file)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one session must never put a file in trouble by itself")
	}
	if fx.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1", fx.reads.Load())
	}
}

func TestRoutineFallbackClassificationsRecordNothing(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	i := 0
	for _, class := range []string{"", "decoder_error", "unsupported_transport", "player_initialization_error", "progressive_drop_repeated", "plan_invalidated", "audio_track_changed", "quality_changed"} {
		i++
		req := playback.ReplanRequestV3{ReplanRequestID: class + "r", Failure: playback.FailureV3{Classification: class}}
		bloemRecordReplanFailureV3(ctx, req, signalRecord("s"+class, fx.file), fx.file)
	}
	trackChange := stallReplan("tc")
	trackChange.Operation = playback.ReplanOperationTrackChangeV3
	bloemRecordReplanFailureV3(ctx, trackChange, signalRecord("stc", fx.file), fx.file)
	// A file the session does not play is never read or recorded.
	bloemRecordReplanFailureV3(ctx, stallReplan("x"), &playback.AttemptRecordV3{SessionID: "sx", EffectiveMediaFileID: fx.file.ID + 1}, fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("y"), signalRecord("sy", fx.file), nil)
	fx.settle()
	if fx.reads.Load() != 0 || fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatalf("reads = %d, in trouble = %v; routine fallbacks must record nothing", fx.reads.Load(), fx.tracker.FileInTrouble(fx.file.ID))
	}
}

func TestSegmentTimeoutRecordsFileFailure(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	probe := playbackStorageProbe
	playbackStorageProbe = func(context.Context, string) rootcheck.Result {
		return rootcheck.Result{Reachable: false, ErrorCode: "eio"}
	}
	t.Cleanup(func() { playbackStorageProbe = probe })
	ctx := context.Background()

	bloemSegmentWaitTimeout(ctx, "t1", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if _, ok := fx.tracker.FolderInTrouble(fx.file.FilePath); !ok {
		t.Fatal("a failing folder check must mark the folder in trouble")
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one timeout is one failure")
	}
	// The same transcode session reports once, however often it times out.
	bloemSegmentWaitTimeout(ctx, "t1", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one transcode session must count once")
	}
	bloemSegmentWaitTimeout(ctx, "t2", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if !fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("two sessions' timeouts on an unreadable file must put it in trouble")
	}
}

func TestSingleSlowEncodeDoesNotDivert(t *testing.T) {
	fx := newSignalFixture(t) // the file reads fine: the encode was only slow
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		bloemSegmentWaitTimeout(ctx, "t1", fx.file.ID, fx.file.FilePath)
	}
	bloemSegmentWaitTimeout(ctx, "t2", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("timeouts on a readable file must not put it in trouble")
	}
	if _, ok := fx.tracker.FolderInTrouble(fx.file.FilePath); ok {
		t.Fatal("a healthy file must not mark its folder")
	}
	if err := preflightPlaybackFile(ctx, fx.file, nil, nil); err != nil {
		t.Fatalf("the primary must still play: %v", err)
	}
}

func TestSegmentTimeoutIgnoresUnknownFile(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	for i := 0; i < 3; i++ {
		bloemSegmentWaitTimeout(context.Background(), "a", 0, "/x")
		bloemSegmentWaitTimeout(context.Background(), "b", 5, "")
	}
	fx.settle()
	if fx.reads.Load() != 0 {
		t.Fatal("a timeout with no file identity must read nothing")
	}
}

func (fx *storagePreflightFixture) playableFile(t *testing.T) *models.MediaFile {
	t.Helper()
	file := fx.file()
	if err := os.WriteFile(file.FilePath, make([]byte, corroborationReadBytes*3), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestCorroborationReadReadsRealFile(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	file := fx.playableFile(t)
	for _, fraction := range []float64{0, 0.5, 0.99, 1.5} {
		if err := corroborationRead(file.FilePath, fraction); err != nil {
			t.Fatalf("read at %v: %v", fraction, err)
		}
	}
	if err := corroborationRead(file.FilePath+".gone", 0); !os.IsNotExist(err) {
		t.Fatalf("missing file read = %v, want not exist", err)
	}
}
