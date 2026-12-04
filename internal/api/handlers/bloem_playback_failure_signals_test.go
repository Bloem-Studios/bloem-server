package handlers

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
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
	previousLedger, previousReplanLedger, previousRead, previousHang, previousProbe, previousCap := bloemSignalLedger, bloemReplanLedger, corroborationRead, corroborationHangAfter, playbackStorageProbe, maxCorroborationReads
	bloemSignalLedger = &signalLedger{}
	bloemReplanLedger = &signalLedger{}
	corroborationHangAfter = 20 * time.Millisecond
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
			select {
			case <-fx.readHang:
			default:
				close(fx.readHang)
			}
		}
		corroboration.wg.Wait()
		corroboration.reads.Wait()
		bloemSignalLedger, bloemReplanLedger, corroborationRead, corroborationHangAfter, playbackStorageProbe, maxCorroborationReads = previousLedger, previousReplanLedger, previousRead, previousHang, previousProbe, previousCap
		corroborationVerdict = nil
		corroboration.mu.Lock()
		corroboration.inFlight = nil
		corroboration.mu.Unlock()
		confirmedErrors.mu.Lock()
		confirmedErrors.files = nil
		confirmedErrors.mu.Unlock()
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

// verdicts reports each corroboration read's end on a channel.
func (fx *signalFixture) verdicts() chan bool {
	ch := make(chan bool, 16)
	corroborationVerdict = func(_ int, failed bool) { ch <- failed }
	return ch
}

// Storage that lists files but blocks their reads: the first session's read
// hangs and counts as failure 1; a second session's signal, with that read
// still blocked, is corroborated by it and puts the file in trouble.
func TestHungReadCountsAsFailure(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	verdicts := fx.verdicts()
	ctx := context.Background()

	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	if failed := <-verdicts; !failed {
		t.Fatal("a read still blocked at the threshold must count as a failure")
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one hung read is failure 1, not trouble")
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	fx.settle()
	if fx.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1: the second session needs no new read", fx.reads.Load())
	}
	if !fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("two sessions' reports of a file whose read stays hung must put it in trouble")
	}
}

// A young read in flight neither counts nor spends the session's report.
func TestYoungReadInFlightDoesNotSpendReport(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	corroborationHangAfter = time.Hour
	ctx := context.Background()
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	if !bloemSignalLedger.first("file\x00s2\x00" + fx.file.FilePath) {
		t.Fatal("a dropped signal must leave its session's report unspent")
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("nothing was corroborated")
	}
}

// siblingFile is another file of the same library under root.
func siblingFile(fx *signalFixture, root string, id int) *models.MediaFile {
	return &models.MediaFile{ID: id, MediaFolderID: fx.file.MediaFolderID, FilePath: filepath.Join(root, "other"+strconv.Itoa(id)+".mkv")}
}

// With every read slot held by a segment-started read hung past the threshold,
// a replan signal for another file under the same root is corroborated.
func TestFullCapCorroboratedByHungReadOfSameRoot(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	maxCorroborationReads = 1
	verdicts := fx.verdicts()
	ctx := context.Background()

	bloemSegmentWaitTimeout(ctx, "t1", fx.file.ID, fx.file.FilePath)
	<-verdicts  // the slot is held by a read hung past the threshold
	fx.settle() // and its root is resolved

	sibling := siblingFile(fx, fx.root, 77)
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", sibling), sibling)
	fx.settle()
	if fx.tracker.FileInTrouble(sibling.ID) {
		t.Fatal("one corroborated signal is failure 1")
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r3"), signalRecord("s3", sibling), sibling)
	fx.settle()
	if !fx.tracker.FileInTrouble(sibling.ID) {
		t.Fatal("two sessions' signals corroborated by a hung read of the root must put the file in trouble")
	}
}

// A library has several roots: reads hung on root A say nothing about a
// stalled stream from healthy root B.
func TestFullCapNotCorroboratedByHungReadOfOtherRoot(t *testing.T) {
	fx := newSignalFixture(t)
	rootB := t.TempDir()
	SetStorageFolderResolver(storageFolderResolverFunc(func(_ context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
		out := make([]storagetrouble.Folder, len(paths))
		for i, p := range paths {
			for _, root := range []string{fx.root, rootB} {
				if filepath.Dir(p) == root {
					out[i] = storagetrouble.Folder{LibraryID: libraryID, Root: root}
				}
			}
		}
		return out, nil
	}))
	fx.readHang = make(chan struct{})
	maxCorroborationReads = 1
	verdicts := fx.verdicts()
	ctx := context.Background()

	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	<-verdicts
	fx.settle() // root A is resolved

	onB := siblingFile(fx, rootB, 78)
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", onB), onB)
	bloemRecordReplanFailureV3(ctx, stallReplan("r3"), signalRecord("s3", onB), onB)
	fx.settle()
	if fx.tracker.FileInTrouble(onB.ID) {
		t.Fatal("a hung read of root A must not corroborate a stall on root B of the same library")
	}
}

// A segment signal dropped for a young read in flight is not spent: the same
// session can report the file again.
func TestDroppedSegmentSignalCanReportAgain(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	corroborationHangAfter = time.Hour
	ctx := context.Background()

	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	bloemSegmentWaitTimeout(ctx, "t2", fx.file.ID, fx.file.FilePath) // young read in flight: dropped
	close(fx.readHang)                                               // later reads return at once
	fx.settle()
	corroboration.reads.Wait()
	before := fx.reads.Load()
	bloemSegmentWaitTimeout(ctx, "t2", fx.file.ID, fx.file.FilePath)
	fx.settle()
	if fx.reads.Load() != before+1 {
		t.Fatalf("reads = %d, want %d: the dropped signal's session must be heard again", fx.reads.Load(), before+1)
	}
}

// slowRoots makes every root lookup block until release is closed, holds every
// read until fx.readHang is closed, uses the production hang threshold and
// records the logs. Call it inside a synctest bubble.
func (fx *signalFixture) slowRoots(t *testing.T) (release chan struct{}, lookups *atomic.Int32, logs *recordingLogHandler) {
	t.Helper()
	release, lookups, logs = make(chan struct{}), &atomic.Int32{}, &recordingLogHandler{}
	fx.readHang = make(chan struct{})
	corroborationHangAfter = 15 * time.Second
	SetStorageFolderResolver(storageFolderResolverFunc(func(_ context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
		lookups.Add(1)
		<-release // a database far slower than the hang threshold
		out := make([]storagetrouble.Folder, len(paths))
		for i := range paths {
			out[i] = storagetrouble.Folder{LibraryID: libraryID, Root: fx.root}
		}
		return out, nil
	}))
	warnLimiter.mu.Lock()
	previousWarns := warnLimiter.last
	warnLimiter.last = nil
	warnLimiter.mu.Unlock()
	previousLog := slog.Default()
	slog.SetDefault(slog.New(logs))
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		slog.SetDefault(previousLog)
		warnLimiter.mu.Lock()
		warnLimiter.last = previousWarns
		warnLimiter.mu.Unlock()
	})
	return release, lookups, logs
}

// hangWarned reports whether a read was logged as hung.
func hangWarned(logs *recordingLogHandler) bool {
	logs.mu.Lock()
	defer logs.mu.Unlock()
	for _, entry := range logs.entries {
		if strings.Contains(entry, "corroborating read of a media file is blocked") {
			return true
		}
	}
	return false
}

// A database slower than the hang threshold, while the reads return their
// data, must never turn a healthy read into a hang.
func TestSlowRootLookupNeverFakesAHang(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fx := newSignalFixture(t)
		release, lookups, logs := fx.slowRoots(t)
		maxCorroborationReads = 32
		verdicts := fx.verdicts()
		ctx := context.Background()

		const files = 12
		for i := range files {
			file := siblingFile(fx, fx.root, 100+i)
			bloemRecordReplanFailureV3(ctx, stallReplan("r"), signalRecord("s"+strconv.Itoa(i), file), file)
		}
		synctest.Wait()
		if lookups.Load() != files {
			t.Fatalf("root lookups started = %d, want %d", lookups.Load(), files)
		}
		time.Sleep(time.Second) //nolint:forbidigo // synctest fake clock: sleeping advances time; nothing waits on the real clock.
		close(fx.readHang)      // every read returns its data; every root lookup stays blocked
		synctest.Wait()
		time.Sleep(2 * corroborationHangAfter) //nolint:forbidigo // synctest fake clock, as above.
		close(release)
		fx.settle()

		if len(verdicts) != files {
			t.Fatalf("verdicts = %d, want %d", len(verdicts), files)
		}
		for range files {
			if <-verdicts {
				t.Fatal("a read that returned its data was judged hung while its root lookup was slow")
			}
		}
		if hangWarned(logs) {
			t.Fatal("no read hung, yet a hang was logged")
		}
		for i := range files {
			if fx.tracker.FileInTrouble(100 + i) {
				t.Fatalf("file %d is in trouble", 100+i)
			}
		}
	})
}

// A read that stays blocked is judged hung at the threshold, however long the
// root lookup beside it takes.
func TestHungReadVerdictAtThresholdDespiteSlowRootLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fx := newSignalFixture(t)
		release, lookups, logs := fx.slowRoots(t)
		verdicts := fx.verdicts()
		ctx := context.Background()

		bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
		synctest.Wait()
		if lookups.Load() != 1 {
			t.Fatalf("root lookups started = %d, want 1", lookups.Load())
		}
		time.Sleep(corroborationHangAfter - time.Millisecond) //nolint:forbidigo // synctest fake clock: sleeping advances time; nothing waits on the real clock.
		synctest.Wait()
		if len(verdicts) != 0 {
			t.Fatal("a verdict came before the hang threshold")
		}
		time.Sleep(time.Millisecond) //nolint:forbidigo // synctest fake clock, as above.
		synctest.Wait()
		select {
		case failed := <-verdicts:
			if !failed {
				t.Fatal("a read still blocked at the threshold must count as a failure")
			}
		default:
			t.Fatal("no verdict at the hang threshold while the root lookup was blocked")
		}
		if !hangWarned(logs) {
			t.Fatal("a hung read must be logged")
		}
		close(release)
		fx.settle()
	})
}

func TestOneRequestCountsOnce(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	record := signalRecord("s1", fx.file)
	// Client retries of one replan request are one report.
	for range 3 {
		bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
		fx.settle()
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one replan request must count once, however often it is retried")
	}
	if fx.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1", fx.reads.Load())
	}
}

// Once a read has confirmed a storage error, the same session's next failed
// replan of the file counts as its second failure: a lone viewer is not left
// to start again before the copy plays. It needs no second read.
func TestConfirmedStorageErrorLetsSameSessionCountAgain(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	record := signalRecord("s1", fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one report is one failure")
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), record, fx.file)
	fx.settle()
	if !fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("a second failed replan of a file whose read returned a storage error must put it in trouble")
	}
	if fx.reads.Load() != 1 {
		t.Fatalf("reads = %d, want 1", fx.reads.Load())
	}
}

// A confirmed error lets one session count twice, never more: once the file's
// first trouble has passed, the same session's further reports add nothing.
func TestConfirmedStorageErrorCountsSameSessionOnlyTwice(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	tracker := storagetrouble.New(storagetrouble.Options{
		Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: true} },
		Now:   func() time.Time { return time.Unix(0, clock.Load()) },
	})
	storagetrouble.SetDefault(tracker)
	record := signalRecord("s1", fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
	fx.settle()
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), record, fx.file)
	fx.settle()
	if !tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("the session's two reports of a confirmed error must put the file in trouble")
	}
	clock.Add(int64(time.Hour)) // the trouble and its failures have expired
	if tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("the trouble must have expired")
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r3"), record, fx.file)
	fx.settle()
	bloemRecordReplanFailureV3(ctx, stallReplan("r4"), record, fx.file)
	fx.settle()
	if tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one session counted more than twice")
	}
}

// A hang is not an error: the same session's next report still waits for
// another session.
func TestHungReadKeepsDistinctSessions(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readHang = make(chan struct{})
	verdicts := fx.verdicts()
	ctx := context.Background()
	record := signalRecord("s1", fx.file)
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), record, fx.file)
	if failed := <-verdicts; !failed {
		t.Fatal("a read still blocked at the threshold must count as a failure")
	}
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), record, fx.file)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one session's reports of a hung file must not put it in trouble")
	}
}

// A read that returns the data clears an earlier error: the same session's
// next report is not a second failure.
func TestHealthyReadClearsConfirmedError(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	bloemRecordReplanFailureV3(ctx, stallReplan("r1"), signalRecord("s1", fx.file), fx.file)
	fx.settle()
	fx.readErr = nil
	bloemRecordReplanFailureV3(ctx, stallReplan("r2"), signalRecord("s2", fx.file), fx.file)
	fx.settle()
	bloemRecordReplanFailureV3(ctx, stallReplan("r3"), signalRecord("s1", fx.file), fx.file)
	fx.settle()
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("a file whose latest read returned its data must not take a second failure from the same session")
	}
}

// Segment timeouts keep one report per session and file, error or not.
func TestConfirmedStorageErrorDoesNotRepeatSegmentSignals(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	for range 3 {
		bloemSegmentWaitTimeout(ctx, "t1", fx.file.ID, fx.file.FilePath)
		fx.settle()
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("one transcode session's timeouts must count once")
	}
}

// The native players' read-stall classifications are signals; each still
// needs the corroborating read.
func TestNativeReadStallClassificationsAreSignals(t *testing.T) {
	fx := newSignalFixture(t)
	ctx := context.Background()
	classes := []string{
		"transport_stall", "http_failure", "source_unavailable", // Android and Android TV
		"playback_error", "network_degraded", // Apple
	}
	for i, class := range classes {
		req := playback.ReplanRequestV3{ReplanRequestID: "r", Failure: playback.FailureV3{Classification: class}}
		bloemRecordReplanFailureV3(ctx, req, signalRecord("s"+strconv.Itoa(i), fx.file), fx.file)
		fx.settle()
	}
	if fx.reads.Load() != int32(len(classes)) {
		t.Fatalf("reads = %d, want %d", fx.reads.Load(), len(classes))
	}
	if fx.tracker.FileInTrouble(fx.file.ID) {
		t.Fatal("a file whose data reads fine must not be put in trouble")
	}
}

func TestRoutineFallbackClassificationsRecordNothing(t *testing.T) {
	fx := newSignalFixture(t)
	fx.readErr = syscall.EIO
	ctx := context.Background()
	i := 0
	for _, class := range []string{"", "decoder_error", "unsupported_transport", "player_initialization_error", "progressive_drop_repeated", "plan_invalidated", "audio_track_changed", "quality_changed",
		// Android's codec, render and generic failures.
		"decoder_failure", "player_failure", "decoder_no_output", "render_startup_failure", "dv7_transform_stall",
		"unsupported_dolby_vision_profile", "unsupported_audio_encoding", "unsupported_audio_layout", "none"} {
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
