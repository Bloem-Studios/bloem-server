package handlers

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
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
// so it takes two sessions. A file in trouble makes the preflight answer
// unavailable and the fallback copy plays (2026-12-02 storage fallback).

func init() {
	playback.SegmentWaitTimeoutHook = bloemSegmentWaitTimeout
}

// replanReadStallClassifications are the replan failure classifications that
// say the stream stopped arriving, which is what unreadable storage looks
// like. The web player sends them from web/src/player/engine/protocol.ts
// (ENGINE_READ_FAILED, ENGINE_STARTUP_TIMEOUT) and VideoPlayer.tsx (a stream
// that never started). Codec, transport and plan classifications (decoder_error,
// unsupported_transport, player_initialization_error, progressive_drop_repeated,
// plan_invalidated reasons) are routine fallback on healthy files and are never
// signals.
var replanReadStallClassifications = map[string]bool{
	"browser_engine_read_failed":     true,
	"browser_engine_startup_timeout": true,
	"startup_timeout":                true,
}

const (
	// corroborationReadBytes is how much of the file the check reads.
	corroborationReadBytes = 64 << 10
	// maxCorroborationReads caps the reads in flight at once; a signal that
	// finds the cap reached is dropped.
	maxCorroborationReads = 8
	// signalMemory is how long a session's report of a file is remembered.
	signalMemory = 10 * time.Minute
	// maxSignalMemory bounds the remembered reports.
	maxSignalMemory = 4096
)

// corroborationTimeout bounds the corroborating read, a variable for tests.
var corroborationTimeout = 3 * time.Second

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
			return false
		}
	}
	l.seen[key] = now
	return true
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

// corroboration tracks the reads in flight.
var corroboration struct {
	wg       sync.WaitGroup
	inFlight sync.Map // file id -> struct{}
	active   atomic.Int32
}

// bloemRecordReplanFailureV3 turns a replan's report of a stalled stream into a
// corroborated file failure. The file is the one the session stored and the
// handler loaded, never an id from the request. It runs once per replan
// request and once per session and file, however often a client retries.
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
	if !bloemSignalLedger.first("replan\x00" + record.SessionID + "\x00" + req.ReplanRequestID) {
		return
	}
	var fraction float64
	if file.Duration > 0 && req.PositionSeconds > 0 && req.PositionSeconds < float64(file.Duration) {
		fraction = req.PositionSeconds / float64(file.Duration)
	}
	bloemCorroborateFailure(ctx, record.SessionID, file, fraction)
}

// bloemSegmentWaitTimeout is playback.SegmentWaitTimeoutHook: a stalled
// transcode of a catalog file, reported at most once per transcode session.
func bloemSegmentWaitTimeout(ctx context.Context, sessionID string, mediaFileID int, inputPath string) {
	if storagetrouble.Default() == nil || mediaFileID <= 0 || inputPath == "" {
		return
	}
	if !bloemSignalLedger.first("transcode\x00" + sessionID + "\x00" + inputPath) {
		return
	}
	bloemCorroborateFailure(ctx, sessionID, &models.MediaFile{ID: mediaFileID, FilePath: inputPath}, 0)
}

// bloemCorroborateFailure reads the file off the request path and notes one
// failure of it, once per session, only when the read fails with a storage
// error or hangs. A signal is dropped when the file already has a read in
// flight or the global cap is reached, so a hung mount holds few goroutines.
func bloemCorroborateFailure(ctx context.Context, sessionID string, file *models.MediaFile, fraction float64) {
	if !bloemSignalLedger.first("file\x00" + sessionID + "\x00" + file.FilePath) {
		return
	}
	if corroboration.active.Add(1) > maxCorroborationReads {
		corroboration.active.Add(-1)
		return
	}
	if _, running := corroboration.inFlight.LoadOrStore(file.ID, struct{}{}); running {
		corroboration.active.Add(-1)
		return
	}
	read := make(chan error, 1)
	release := func() {
		corroboration.inFlight.Delete(file.ID)
		corroboration.active.Add(-1)
	}
	go func() {
		defer release()
		read <- corroborationRead(file.FilePath, fraction)
	}()
	corroboration.wg.Add(1)
	go func(ctx context.Context) {
		defer corroboration.wg.Done()
		timer := time.NewTimer(corroborationTimeout)
		defer timer.Stop()
		select {
		case err := <-read:
			if _, storage := storageErrnoReason(err); err == nil || !storage {
				return
			}
		case <-timer.C:
		}
		tracker := storagetrouble.Default()
		if tracker == nil {
			return
		}
		tracker.RecordFileFailure(file.ID, file.FilePath)
		bloemCheckFileFolder(ctx, file)
	}(context.WithoutCancel(ctx))
}

// bloemCheckFileFolder checks the file's folder in the background, which marks
// it only when the check fails. The file is loaded when the signal knew only
// its id and path.
func bloemCheckFileFolder(ctx context.Context, file *models.MediaFile) {
	if file.MediaFolderID <= 0 {
		segmentTimeoutFiles.mu.RLock()
		lookup := segmentTimeoutFiles.lookup
		segmentTimeoutFiles.mu.RUnlock()
		if lookup == nil {
			return
		}
		loadCtx, cancel := context.WithTimeout(ctx, storageTroubleJobTimeout)
		defer cancel()
		loaded, err := lookup.GetByID(loadCtx, file.ID)
		if err != nil || loaded == nil {
			return
		}
		if loaded.FilePath != file.FilePath {
			slog.DebugContext(ctx, "not checking a folder: the file's path changed since the signal",
				"component", "storagetrouble", "file_id", file.ID)
			return
		}
		file = loaded
	}
	bloemStorageTrouble.report(ctx, storageTroubleCheck, file, "")
}
