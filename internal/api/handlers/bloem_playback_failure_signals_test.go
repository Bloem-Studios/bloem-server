package handlers

import (
	"context"
	"os"
	"testing"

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

func failureReplan(classification string) playback.ReplanRequestV3 {
	return playback.ReplanRequestV3{Failure: playback.FailureV3{Classification: classification}}
}

func (fx *storagePreflightFixture) playableFile(t *testing.T) *models.MediaFile {
	t.Helper()
	file := fx.file()
	if err := os.WriteFile(file.FilePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestTwoReportedFailuresPutFileInTrouble(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	file := fx.playableFile(t)
	record := &playback.AttemptRecordV3{EffectiveMediaFileID: file.ID}
	ctx := context.Background()

	bloemRecordReplanFailureV3(ctx, failureReplan("decoder_failed"), record, file)
	if fx.tracker.FileInTrouble(file.ID) {
		t.Fatal("one reported failure must not put the file in trouble")
	}
	if err := preflightPlaybackFile(ctx, file, nil, nil); err != nil {
		t.Fatalf("preflight after one failure = %v", err)
	}
	bloemRecordReplanFailureV3(ctx, failureReplan("decoder_failed"), record, file)
	if !fx.tracker.FileInTrouble(file.ID) {
		t.Fatal("two reported failures must put the file in trouble")
	}
	if err := preflightPlaybackFile(ctx, file, nil, nil); !isPlaybackFileUnavailable(err) {
		t.Fatalf("preflight of a file in trouble = %v, want unavailable", err)
	}
}

func TestReportedFailureIgnoresNonFailuresAndForeignFiles(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	file := fx.playableFile(t)
	record := &playback.AttemptRecordV3{EffectiveMediaFileID: file.ID}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		bloemRecordReplanFailureV3(ctx, failureReplan(""), record, file)
		bloemRecordReplanFailureV3(ctx, failureReplan("audio_track_changed"), record, file)
		bloemRecordReplanFailureV3(ctx, failureReplan("quality_changed"), record, file)
		trackChange := failureReplan("decoder_failed")
		trackChange.Operation = playback.ReplanOperationTrackChangeV3
		bloemRecordReplanFailureV3(ctx, trackChange, record, file)
		// A file the session does not play is never recorded.
		bloemRecordReplanFailureV3(ctx, failureReplan("decoder_failed"), &playback.AttemptRecordV3{EffectiveMediaFileID: file.ID + 1}, file)
		bloemRecordReplanFailureV3(ctx, failureReplan("decoder_failed"), record, nil)
	}
	if fx.tracker.FileInTrouble(file.ID) {
		t.Fatal("no failure was reported, yet the file is in trouble")
	}
}

func TestSegmentTimeoutRecordsFileFailure(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	file := fx.playableFile(t)
	SetPlaybackFileLookup(failureSignalFiles{file: file})
	t.Cleanup(func() { SetPlaybackFileLookup(nil) })
	previousProbe := playbackStorageProbe
	playbackStorageProbe = func(context.Context, string) rootcheck.Result {
		return rootcheck.Result{Reachable: false, ErrorCode: "eio"}
	}
	t.Cleanup(func() { playbackStorageProbe = previousProbe })
	ctx := context.Background()

	bloemSegmentWaitTimeout(ctx, file.ID, file.FilePath)
	segmentTimeoutChecks.wg.Wait()
	bloemStorageTrouble.wait()
	// The folder check found the root unreachable and marked it.
	if _, ok := fx.tracker.FolderInTrouble(file.FilePath); !ok {
		t.Fatal("a failing folder check must mark the folder in trouble")
	}

	other := fx.playableFile(t)
	other.ID = 99
	bloemSegmentWaitTimeout(ctx, other.ID, other.FilePath)
	bloemSegmentWaitTimeout(ctx, other.ID, other.FilePath)
	segmentTimeoutChecks.wg.Wait()
	if !fx.tracker.FileInTrouble(other.ID) {
		t.Fatal("two segment timeouts must put the file in trouble")
	}
}

func TestSingleSlowEncodeDoesNotDivert(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	file := fx.playableFile(t)
	SetPlaybackFileLookup(failureSignalFiles{file: file})
	t.Cleanup(func() { SetPlaybackFileLookup(nil) })
	previousProbe := playbackStorageProbe
	playbackStorageProbe = func(context.Context, string) rootcheck.Result {
		return rootcheck.Result{Reachable: true}
	}
	t.Cleanup(func() { playbackStorageProbe = previousProbe })

	bloemSegmentWaitTimeout(context.Background(), file.ID, file.FilePath)
	segmentTimeoutChecks.wg.Wait()
	bloemStorageTrouble.wait()
	if fx.tracker.FileInTrouble(file.ID) {
		t.Fatal("one timeout must not put the file in trouble")
	}
	if _, ok := fx.tracker.FolderInTrouble(file.FilePath); ok {
		t.Fatal("a healthy folder check must not mark the folder")
	}
	if err := preflightPlaybackFile(context.Background(), file, nil, nil); err != nil {
		t.Fatalf("the primary must still play after one timeout: %v", err)
	}
}

func TestSegmentTimeoutIgnoresUnknownFile(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	for i := 0; i < 3; i++ {
		bloemSegmentWaitTimeout(context.Background(), 0, "/x")
		bloemSegmentWaitTimeout(context.Background(), 5, "")
	}
	if fx.tracker.FileInTrouble(0) || fx.tracker.FileInTrouble(5) {
		t.Fatal("a timeout with no file identity must record nothing")
	}
}
