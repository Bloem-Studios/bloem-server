package handlers

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// Storage that lists its files but will not return their data gives the
// preflight no error to learn from. Two signals stand in for it:
//
//   - a client replan that reports a stalled read of the stream, and
//   - a transcode segment wait that timed out with the encoder producing
//     nothing.
//
// Neither is proof: players also fail on codecs, and encodes also stall. So a
// signal is corroborated before it counts. A bounded read of the file itself,
// near where playback failed, runs off the request path, and only a read that
// errors with a storage error or hangs records one failure. The tracker puts a
// file in trouble at its second failure, and one session reports a file once,
// so it takes two sessions. The exception is a read that returned a storage
// error, which is proof rather than a guess: the same session's next failed
// replan of that file then counts too, once, so a lone viewer reaches the copy
// without starting again. A hang still takes two sessions. A file in trouble
// makes the preflight answer unavailable and the fallback copy plays
// (2026-12-02 storage fallback).
//
// A transcode node keeps no trouble state. Its segment response carries
// playback.StalledInputHeader when the wait saw its encoder stall, and the core
// that relays it reports the session's file here (bloemRelayedSegmentStall).

func init() {
	playback.SegmentWaitTimeoutHook = bloemSegmentWaitTimeout
}

// replanReadStallClassifications are the replan failure classifications that
// say the stream stopped arriving or the server could not deliver it, which is
// what unreadable storage looks like:
//
//   - web: browser_engine_read_failed and browser_engine_startup_timeout
//     (web/src/player/engine/protocol.ts) and startup_timeout (VideoPlayer.tsx,
//     a stream that never started);
//   - Android and Android TV (engine/.../feature/player/PlaybackFailures.kt):
//     transport_stall (bytes stopped arriving, or never started),
//     http_failure (the server answered an error) and source_unavailable (the
//     stream is not where the plan said);
//   - Apple (BloemPlayback SessionVocabulary.swift): playback_error (the
//     engine starved of data, or could not deliver the profile) and
//     network_degraded.
//
// Some of these also follow a network or codec failure on a healthy file; the
// corroborating read of the file is what keeps those from counting. Pure codec,
// render, transport-choice and plan classifications (decoder_error,
// decoder_failure, decoder_no_output, render_startup_failure, player_failure,
// unsupported_* and the Dolby Vision transforms, unsupported_transport,
// player_initialization_error, progressive_drop_repeated, plan_invalidated)
// are routine fallback and are never signals.
var replanReadStallClassifications = map[string]bool{
	"browser_engine_read_failed":     true,
	"browser_engine_startup_timeout": true,
	"startup_timeout":                true,
	"transport_stall":                true,
	"http_failure":                   true,
	"source_unavailable":             true,
	"playback_error":                 true,
	"network_degraded":               true,
}

const (
	// corroborationReadBytes is how much of the file the check reads.
	corroborationReadBytes = 64 << 10
	// signalWarnEvery spaces the warnings about a signal that cannot be heard.
	signalWarnEvery = time.Minute
	// signalMemory is how long a session's report of a file is remembered.
	signalMemory = 10 * time.Minute
	// maxSignalMemory bounds the remembered reports.
	maxSignalMemory = 4096
)

// corroborationHangAfter is how long the corroborating read may stay blocked
// before it counts as a hang; a spun-down disk takes 5 to 15 seconds to answer
// a first read. A read that returns a storage error counts at once. Variable
// for tests. (The preflight's own, shorter bound is unrelated.)
var corroborationHangAfter = 15 * time.Second

// maxCorroborationReads caps the reads in flight at once, a variable for tests.
var maxCorroborationReads = 8

// corroborationVerdict, when set, is told how each read ended (a test seam).
var corroborationVerdict func(fileID int, failed bool)

// warnLimiter spaces a warning, keyed by what it is about.
var warnLimiter struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func bloemSignalWarn(ctx context.Context, key, msg string, args ...any) {
	now := time.Now()
	warnLimiter.mu.Lock()
	if warnLimiter.last == nil {
		warnLimiter.last = make(map[string]time.Time)
	}
	if at, ok := warnLimiter.last[key]; ok && now.Sub(at) < signalWarnEvery {
		warnLimiter.mu.Unlock()
		return
	}
	warnLimiter.last[key] = now
	warnLimiter.mu.Unlock()
	slog.WarnContext(ctx, "storage failure signal degraded", append([]any{"component", "storagetrouble", "detail", msg}, args...)...)
}

// corroborationRead reads a sample of the file near position fraction of its
// length (0 when unknown), a seam for tests. It owns its buffer, so a caller
// that gave up never races with a read still in flight.
var corroborationRead = func(path string, fraction float64) error {
	f, err := fspath.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	n := int64(corroborationReadBytes)
	if n > size {
		n = size
	}
	if n == 0 {
		return nil
	}
	off := int64(float64(size) * fraction)
	if off < 0 || off > size-n {
		off = size - n
	}
	if fraction <= 0 {
		off = 0
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// signalLedger remembers which reports were already counted.
type signalLedger struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

var bloemSignalLedger = &signalLedger{}
var bloemReplanLedger = &signalLedger{}

// unspend removes key from the ledger (used when a corroborating read proves
// storage healthy so the session is not blinded to real failures for 10 min).
func (l *signalLedger) unspend(key string) {
	l.mu.Lock()
	delete(l.seen, key)
	l.mu.Unlock()
}

// spent reports whether key was counted within signalMemory, remembering
// nothing.
func (l *signalLedger) spent(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	at, ok := l.seen[key]
	return ok && time.Since(at) < signalMemory
}

// first reports whether key is new, remembering it.
func (l *signalLedger) first(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = make(map[string]time.Time)
	}
	if at, ok := l.seen[key]; ok && now.Sub(at) < signalMemory {
		return false
	}
	if len(l.seen) >= maxSignalMemory {
		for k, at := range l.seen {
			if now.Sub(at) >= signalMemory {
				delete(l.seen, k)
			}
		}
		if len(l.seen) >= maxSignalMemory {
			// Evict the oldest entry instead of failing closed server-wide
			// when one looping client floods the ledger.
			var oldestKey string
			var oldestAt time.Time
			for k, at := range l.seen {
				if oldestKey == "" || at.Before(oldestAt) {
					oldestKey, oldestAt = k, at
				}
			}
			if oldestKey != "" {
				delete(l.seen, oldestKey)
			}
			bloemSignalWarn(context.Background(), "ledger_full", "storage failure signal ledger reached capacity; evicting oldest entry")
		}
	}
	l.seen[key] = now
	return true
}

// confirmedErrors remembers, by file id, the path of each file whose latest
// corroborating read returned a storage error, and when. A read that returns
// the data forgets it; a hang leaves it as it was.
var confirmedErrors struct {
	mu    sync.Mutex
	files map[int]confirmedError
}

type confirmedError struct {
	path string
	at   time.Time
}

// noteReadVerdict records how a corroborating read of file ended: erred is a
// storage error, healthy a read that returned the data.
func noteReadVerdict(file *models.MediaFile, erred, healthy bool) {
	if !erred && !healthy {
		return
	}
	now := time.Now()
	confirmedErrors.mu.Lock()
	defer confirmedErrors.mu.Unlock()
	if healthy {
		delete(confirmedErrors.files, file.ID)
		return
	}
	if confirmedErrors.files == nil {
		confirmedErrors.files = make(map[int]confirmedError)
	}
	if len(confirmedErrors.files) >= maxSignalMemory {
		for id, e := range confirmedErrors.files {
			if now.Sub(e.at) >= signalMemory {
				delete(confirmedErrors.files, id)
			}
		}
		if len(confirmedErrors.files) >= maxSignalMemory {
			return
		}
	}
	confirmedErrors.files[file.ID] = confirmedError{path: file.FilePath, at: now}
}

// errorConfirmed reports whether a read of file, at its current path,
// returned a storage error within signalMemory.
func errorConfirmed(file *models.MediaFile) bool {
	confirmedErrors.mu.Lock()
	defer confirmedErrors.mu.Unlock()
	e, ok := confirmedErrors.files[file.ID]
	return ok && e.path == file.FilePath && time.Since(e.at) < signalMemory
}

var segmentTimeoutFiles struct {
	mu     sync.RWMutex
	lookup FilePathResolver
}

// SetPlaybackFileLookup installs the lookup the segment timeout signal uses to
// find the timed-out file's library. nil removes it; the failure is then still
// corroborated and noted, but the folder is not checked.
func SetPlaybackFileLookup(l FilePathResolver) {
	segmentTimeoutFiles.mu.Lock()
	segmentTimeoutFiles.lookup = l
	segmentTimeoutFiles.mu.Unlock()
}

// corroborationFlight is one read in flight: when it started and the library
// root holding its file, resolved beside the read ("" until then, or when
// unknown).
type corroborationFlight struct {
	started time.Time
	root    string
	waiters []string // distinct session keys waiting on this in-flight read
}

// corroboration tracks the reads in flight, by file id. A read blocked in the
// kernel stays here until it returns; its age is itself evidence.
var corroboration struct {
	wg       sync.WaitGroup // verdicts and folder checks
	reads    sync.WaitGroup // the reads themselves, which may stay blocked
	mu       sync.Mutex
	inFlight map[int]corroborationFlight
}

// bloemRecordReplanFailureV3 turns a replan's report of a stalled stream into a
// corroborated file failure. The file is the one the session stored and the
// handler loaded, never an id from the request. It runs once per replan
// request, however often a client retries, and once per session and file, or
// twice when a read has confirmed a storage error.
func bloemRecordReplanFailureV3(ctx context.Context, req playback.ReplanRequestV3, record *playback.AttemptRecordV3, file *models.MediaFile) {
	if storagetrouble.Default() == nil || record == nil || file == nil || file.ID <= 0 || file.ID != record.EffectiveMediaFileID {
		return
	}
	// The second pass of a replan the proxy retry runs again is the same report.
	if retry := keyRetryFromContext(ctx); retry != nil && retry.unkeyed {
		return
	}
	switch req.EffectiveOperation() {
	case playback.ReplanOperationFailureRecoveryV3, playback.ReplanOperationSeekFailureRecoveryV3:
	default:
		return
	}
	if !replanReadStallClassifications[req.Failure.Classification] {
		return
	}
	fileKey := "file\x00" + record.SessionID + "\x00" + file.FilePath
	if bloemSignalLedger.spent(fileKey) && bloemSignalLedger.spent("again\x00"+fileKey) {
		return
	}
	if !bloemReplanLedger.first("replan\x00" + record.SessionID + "\x00" + req.ReplanRequestID) {
		return
	}
	var fraction float64
	if file.Duration > 0 && req.PositionSeconds > 0 && req.PositionSeconds < float64(file.Duration) {
		fraction = req.PositionSeconds / float64(file.Duration)
	}
	bloemCorroborateFailure(ctx, record.SessionID, file, fraction, true)
}

// bloemSegmentWaitTimeout is playback.SegmentWaitTimeoutHook: a stalled
// transcode of a catalog file, reported at most once per session and file.
func bloemSegmentWaitTimeout(ctx context.Context, sessionID string, mediaFileID int, inputPath string) {
	if storagetrouble.Default() == nil || mediaFileID <= 0 || inputPath == "" {
		return
	}
	bloemCorroborateFailure(ctx, sessionID, &models.MediaFile{ID: mediaFileID, FilePath: inputPath}, 0, false)
}

// bloemRelayedSegmentStall takes a relayed transcode node's segment response
// headers. It removes playback.StalledInputHeader, which is never the
// client's, and when it was set on a media segment, corroborates the stall
// against the file the playback session plays, as bloemSegmentWaitTimeout does
// for a local transcode. The session and file are looked up off the request
// path.
func (h *PlaybackHandler) bloemRelayedSegmentStall(ctx context.Context, sessionID string, mediaSegment bool, header http.Header) {
	stalled := header.Get(playback.StalledInputHeader) == "1"
	header.Del(playback.StalledInputHeader)
	if !stalled || !mediaSegment || sessionID == "" || storagetrouble.Default() == nil || h.sessionMgr == nil {
		return
	}
	corroboration.wg.Add(1)
	go func(ctx context.Context) {
		defer corroboration.wg.Done()
		session, err := h.sessionMgr.GetSession(sessionID)
		if err != nil || session == nil || session.MediaFileID <= 0 {
			return
		}
		file := bloemLoadSignalFile(ctx, session.MediaFileID)
		if file == nil || file.FilePath == "" {
			bloemSignalWarn(ctx, "relayed_stall_unresolved", "a transcode node's stalled input was not heard: its file could not be loaded",
				"file_id", session.MediaFileID)
			return
		}
		bloemCorroborateFailure(ctx, sessionID, file, 0, false)
	}(context.WithoutCancel(ctx))
}

// bloemCorroborateFailure corroborates one session's signal about a file and
// notes one failure of it, at most once per session and file. A replan signal
// (replan) whose session already reported the file counts once more when a
// read has confirmed a storage error of it, with no new read.
//
//   - The file has a read in flight that is still blocked past the hang
//     threshold: that is the corroboration, so the failure is noted at once.
//   - The file's read is in flight but young: the signal waits for nothing and
//     is dropped, to be heard again.
//   - The reads in flight are at the cap: a read under the same library root
//     (the file's path is under the root the hung read's file resolved to) that
//     has hung past the threshold corroborates, else the signal is dropped with a
//     rate-limited warning.
//   - Otherwise a bounded read starts off the request path; a storage error
//     notes the failure at once, a read still blocked at the threshold notes it
//     then.
//
// A session's report is spent only when it is counted or a read starts for it.
func bloemCorroborateFailure(ctx context.Context, sessionID string, file *models.MediaFile, fraction float64, replan bool) {
	key := "file\x00" + sessionID + "\x00" + file.FilePath
	if replan && bloemSignalLedger.spent(key) {
		if errorConfirmed(file) && bloemSignalLedger.first("again\x00"+key) {
			bloemNoteCorroboratedFailure(ctx, file)
		}
		return
	}
	now := time.Now()
	hangAfter, maxReads := corroborationHangAfter, maxCorroborationReads

	corroboration.mu.Lock()
	if corroboration.inFlight == nil {
		corroboration.inFlight = make(map[int]corroborationFlight)
	}
	if flight, running := corroboration.inFlight[file.ID]; running {
		hung := now.Sub(flight.started) >= hangAfter
		if !hung && len(flight.waiters) < 4 {
			already := false
			for _, w := range flight.waiters {
				if w == key {
					already = true
					break
				}
			}
			if !already {
				flight.waiters = append(flight.waiters, key)
				corroboration.inFlight[file.ID] = flight
			}
		}
		corroboration.mu.Unlock()
		if hung && bloemSignalLedger.first(key) {
			bloemNoteCorroboratedFailure(ctx, file)
		}
		return
	}
	perRootCap := max(1, maxReads/4)
	if len(corroboration.inFlight) >= maxReads || rootInFlightCount(file.FilePath) >= perRootCap {
		hung := hungUnderRoot(file.FilePath, now, hangAfter)
		corroboration.mu.Unlock()
		if hung {
			if bloemSignalLedger.first(key) {
				bloemNoteCorroboratedFailure(ctx, file)
			}
			return
		}
		bloemSignalWarn(ctx, "reads_capped", "storage failure signals are being dropped: the corroborating reads are at their cap, so storage reads are hanging",
			"in_flight", len(corroboration.inFlight))
		return
	}
	if !bloemSignalLedger.first(key) {
		corroboration.mu.Unlock()
		return
	}
	corroboration.inFlight[file.ID] = corroborationFlight{started: now}
	corroboration.mu.Unlock()
	bloemCorroboratingRead(ctx, file, fraction, now, func(healthy bool) {
		if healthy {
			bloemSignalLedger.unspend(key)
			return
		}
		bloemNoteCorroboratedFailure(ctx, file)
		corroboration.mu.Lock()
		fl := corroboration.inFlight[file.ID]
		waiters := fl.waiters
		fl.waiters = nil
		if _, ok := corroboration.inFlight[file.ID]; ok {
			corroboration.inFlight[file.ID] = fl
		}
		corroboration.mu.Unlock()
		for _, wk := range waiters {
			if bloemSignalLedger.first(wk) {
				bloemNoteCorroboratedFailure(ctx, file)
			}
		}
	})
}

// rootInFlightCount counts active flights whose resolved root covers filePath.
// Caller holds corroboration.mu.
func rootInFlightCount(filePath string) int {
	n := 0
	for _, fl := range corroboration.inFlight {
		if fl.root != "" && pathUnderRoot(filePath, fl.root) {
			n++
		}
	}
	return n
}

func pathUnderRoot(filePath, root string) bool {
	root = strings.TrimRight(filepath.Clean(root), "/")
	if root == "" {
		return strings.HasPrefix(filePath, "/")
	}
	clean := filepath.Clean(filePath)
	return clean == root || strings.HasPrefix(clean, root+"/")
}

// bloemCorroboratingRead runs the bounded read of file that the caller has
// put in flight at started, and reaches its verdict off the request path: a
// storage error fails at once, a read still blocked at the hang threshold
// fails then, and a read that returns the data is healthy (noteReadVerdict).
// failed runs on a failure. The returned channel receives the read's error
// when it returns, for a caller that waits on the outcome itself.
func bloemCorroboratingRead(ctx context.Context, file *models.MediaFile, fraction float64, started time.Time, onOutcome func(healthy bool)) <-chan error {
	hangAfter, verdict, readFile := corroborationHangAfter, corroborationVerdict, corroborationRead
	read := make(chan error, 1)
	outcome := make(chan error, 1)
	corroboration.reads.Add(1)
	go func() {
		defer corroboration.reads.Done()
		err := readFile(file.FilePath, fraction)
		read <- err
		outcome <- err
		corroboration.mu.Lock()
		if fl, ok := corroboration.inFlight[file.ID]; ok && fl.started.Equal(started) {
			delete(corroboration.inFlight, file.ID)
		}
		corroboration.mu.Unlock()
	}()
	// The hang clock starts with the read. The root is resolved beside it, so a
	// slow database can neither delay a hang verdict nor fake one.
	timer := time.NewTimer(hangAfter)
	corroboration.wg.Add(2)
	go func(ctx context.Context) {
		defer corroboration.wg.Done()
		bloemResolveFlightRoot(ctx, file, started)
	}(context.WithoutCancel(ctx))
	go func(ctx context.Context) {
		defer corroboration.wg.Done()
		defer timer.Stop()
		var hasFailed, healthy bool
		verdictOf := func(err error) {
			_, hasFailed = storageErrnoReason(err)
			healthy = err == nil
			noteReadVerdict(file, hasFailed, healthy)
		}
		select {
		case err := <-read:
			verdictOf(err)
		case <-timer.C:
			select {
			case err := <-read: // returned as the threshold passed: no hang
				verdictOf(err)
			default:
				hasFailed = true
				bloemSignalWarn(ctx, "read_hung", "a corroborating read of a media file is blocked: its storage lists files but does not return their data",
					"file_id", file.ID)
			}
		}
		if verdict != nil {
			defer verdict(file.ID, hasFailed)
		}
		if hasFailed {
			onOutcome(false)
		} else if healthy {
			onOutcome(true)
		}
	}(context.WithoutCancel(ctx))
	return outcome
}

// bloemPrimaryReads reports whether a bounded read of file, a primary that a
// fallback copy would give way to, returns its data within
// bloemReturnReadWait. A primary that passes its stat may still not read:
// storage that lists its files but not their data passes the stat once the
// file's trouble has expired. The read is the corroborating read the
// per-file signals use, near position when it is known. A read already in
// flight for the file, or a full cap of reads, is no proof of health, so the
// copy stays. A read that fails by the signals' rules (a storage error, or
// still blocked at the hang threshold) counts as one corroborated failure of
// session's, once per session and file, as its failure report would; without
// a session (a start) it counts nothing.
func bloemPrimaryReads(ctx context.Context, sessionID string, file *models.MediaFile, position *float64) bool {
	var fraction float64
	if position != nil && file.Duration > 0 && *position > 0 && *position < float64(file.Duration) {
		fraction = *position / float64(file.Duration)
	}
	now := time.Now()
	corroboration.mu.Lock()
	if corroboration.inFlight == nil {
		corroboration.inFlight = make(map[int]corroborationFlight)
	}
	if _, running := corroboration.inFlight[file.ID]; running || len(corroboration.inFlight) >= maxCorroborationReads {
		corroboration.mu.Unlock()
		slog.InfoContext(ctx, "not leaving a fallback copy for a primary that cannot be read now", logComponentKey, playbackLogValueV3,
			"primary_file_id", file.ID, "read_in_flight", running)
		return false
	}
	corroboration.inFlight[file.ID] = corroborationFlight{started: now}
	corroboration.mu.Unlock()
	outcome := bloemCorroboratingRead(ctx, file, fraction, now, func(healthy bool) {
		if !healthy && sessionID != "" && storagetrouble.Default() != nil && bloemSignalLedger.first("file\x00"+sessionID+"\x00"+file.FilePath) {
			bloemNoteCorroboratedFailure(ctx, file)
		}
	})
	wait := time.NewTimer(bloemReturnReadWait)
	defer wait.Stop()
	select {
	case err := <-outcome:
		if err != nil {
			slog.InfoContext(ctx, "not leaving a fallback copy for a primary whose data does not read", logComponentKey, playbackLogValueV3,
				"primary_file_id", file.ID, "error", err)
		}
		return err == nil
	case <-wait.C:
		slog.InfoContext(ctx, "not leaving a fallback copy for a primary whose data does not read in time", logComponentKey, playbackLogValueV3,
			"primary_file_id", file.ID, "waited", bloemReturnReadWait)
		return false
	case <-ctx.Done():
		return false
	}
}

// bloemResolveFlightRoot finds the library root of the file whose read started
// at started and stores it on that read's in-flight entry, for cap-full
// corroboration. It takes as long as the database does (bounded by
// storageTroubleJobTimeout per lookup) and has no bearing on the read's own
// verdict. A read that has already returned needs no root.
func bloemResolveFlightRoot(ctx context.Context, file *models.MediaFile, started time.Time) {
	current := func() bool {
		corroboration.mu.Lock()
		defer corroboration.mu.Unlock()
		flight, ok := corroboration.inFlight[file.ID]
		return ok && flight.started.Equal(started)
	}
	if !current() {
		return
	}
	file = bloemEnrichFile(ctx, file)
	if !current() {
		return
	}
	root := bloemStorageTrouble.resolveRoot(ctx, file, storageTroubleJobTimeout)
	if root == "" {
		return
	}
	corroboration.mu.Lock()
	if flight, ok := corroboration.inFlight[file.ID]; ok && flight.started.Equal(started) {
		flight.root = root
		corroboration.inFlight[file.ID] = flight
	}
	corroboration.mu.Unlock()
}

// hungUnderRoot reports whether a read whose file is under the same library
// root as path has been blocked past the threshold. A library has several
// roots, and one hung says nothing about another. corroboration.mu must be held.
func hungUnderRoot(path string, now time.Time, hangAfter time.Duration) bool {
	for _, other := range corroboration.inFlight {
		if other.root != "" && now.Sub(other.started) >= hangAfter && (path == other.root || strings.HasPrefix(path, other.root+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

// bloemNoteCorroboratedFailure notes one failure of file and checks its
// folder in the background.
func bloemNoteCorroboratedFailure(ctx context.Context, file *models.MediaFile) {
	tracker := storagetrouble.Default()
	if tracker == nil {
		return
	}
	tracker.RecordFileFailure(file.ID, file.FilePath)
	corroboration.wg.Add(1)
	go func(ctx context.Context) {
		defer corroboration.wg.Done()
		bloemCheckFileFolder(ctx, file)
	}(context.WithoutCancel(ctx))
}

// bloemEnrichFile returns the catalog file for a signal that knew only its id
// and path, or the signal's file when it cannot be loaded or its path changed.
func bloemEnrichFile(ctx context.Context, file *models.MediaFile) *models.MediaFile {
	if file.MediaFolderID > 0 {
		return file
	}
	loaded := bloemLoadSignalFile(ctx, file.ID)
	if loaded == nil {
		return file
	}
	if loaded.FilePath != file.FilePath {
		slog.DebugContext(ctx, "not using the catalog file: its path changed since the signal",
			"component", "storagetrouble", "file_id", file.ID)
		return file
	}
	return loaded
}

// bloemLoadSignalFile loads catalog file id through the installed lookup,
// bounded by storageTroubleJobTimeout; nil when there is none or it fails.
func bloemLoadSignalFile(ctx context.Context, id int) *models.MediaFile {
	segmentTimeoutFiles.mu.RLock()
	lookup := segmentTimeoutFiles.lookup
	segmentTimeoutFiles.mu.RUnlock()
	if lookup == nil {
		return nil
	}
	loadCtx, cancel := context.WithTimeout(ctx, storageTroubleJobTimeout)
	defer cancel()
	loaded, err := lookup.GetByID(loadCtx, id)
	if err != nil || loaded == nil {
		return nil
	}
	return loaded
}

// bloemCheckFileFolder checks the file's folder in the background, which marks
// it only when the check fails.
func bloemCheckFileFolder(ctx context.Context, file *models.MediaFile) {
	bloemStorageTrouble.report(ctx, storageTroubleCheck, bloemEnrichFile(ctx, file), "")
}

// resolveRoot returns the library root holding file, or "" when it cannot be
// resolved within timeout. It runs off the request path.
func (r *storageTroubleReporter) resolveRoot(ctx context.Context, file *models.MediaFile, timeout time.Duration) string {
	if file.MediaFolderID <= 0 {
		return ""
	}
	r.mu.Lock()
	resolver := r.resolver
	r.mu.Unlock()
	if resolver == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	folders, err := resolver.ResolveStorageFolders(ctx, file.MediaFolderID, []string{file.FilePath})
	if err != nil || len(folders) != 1 || !markableStorageFolder(folders[0]) {
		return ""
	}
	return folders[0].Root
}
