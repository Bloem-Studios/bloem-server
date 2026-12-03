package handlers

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// Storage that lists its files but will not return their data gives the
// preflight no error to learn from. Two signals stand in for it, each noting
// one failure of the file the session is playing (the tracker puts a file in
// trouble at its second failure, so a single slow encode diverts no one):
//
//   - a client's replan that reports a playback failure, and
//   - a transcode segment wait that timed out, which also checks the input's
//     folder in the background and marks it only when that check fails.
//
// A file in trouble then makes the preflight answer unavailable, and the
// fallback copy plays (2026-12-02 storage fallback).

func init() {
	playback.SegmentWaitTimeoutHook = bloemSegmentWaitTimeout
}

// replanIntentClassifications are the classifications of a replan that reports
// no failed playback: a viewer's own change, or a subtitle that did not show.
var replanIntentClassifications = map[string]bool{
	"quality_changed":                            true,
	"audio_track_changed":                        true,
	failureSubtitleTrackChangedV3:                true,
	"output_route_changed":                       true,
	playback.FailureSubtitleHLSRenditionFailedV3: true,
	playback.FailureSubtitleEmbeddedFailedV3:     true,
}

// bloemRecordReplanFailureV3 notes one failure of the file a replan's session
// is playing when the replan reports a playback failure. The file is the one
// the session stored and the handler loaded, never an id from the request, and
// a replan notes at most once: the tracker's file map is pruned per record.
func bloemRecordReplanFailureV3(ctx context.Context, req playback.ReplanRequestV3, record *playback.AttemptRecordV3, file *models.MediaFile) {
	tracker := storagetrouble.Default()
	// The second pass of a replan the proxy retry runs again is the same report.
	if retry := keyRetryFromContext(ctx); retry != nil && retry.unkeyed {
		return
	}
	if tracker == nil || record == nil || file == nil || file.ID <= 0 || file.ID != record.EffectiveMediaFileID {
		return
	}
	switch req.EffectiveOperation() {
	case playback.ReplanOperationFailureRecoveryV3, playback.ReplanOperationSeekFailureRecoveryV3:
	default:
		return
	}
	if class := req.Failure.Classification; class == "" || replanIntentClassifications[class] {
		return
	}
	tracker.RecordFileFailure(file.ID, file.FilePath)
}

// PlaybackFileLookup loads a catalog file by id.
type PlaybackFileLookup interface {
	GetByID(ctx context.Context, id int) (*models.MediaFile, error)
}

var segmentTimeoutFiles struct {
	mu     sync.RWMutex
	lookup PlaybackFileLookup
}

// segmentTimeoutChecks tracks the background folder checks, so a stalled
// segment's retries start one check per file and tests can wait for it.
var segmentTimeoutChecks struct {
	wg       sync.WaitGroup
	inFlight sync.Map // file id -> struct{}
	started  atomic.Int64
}

// SetPlaybackFileLookup installs the lookup the segment timeout signal uses to
// find the timed-out file's library. nil removes it; the failure is then still
// noted, but the folder is not checked.
func SetPlaybackFileLookup(l PlaybackFileLookup) {
	segmentTimeoutFiles.mu.Lock()
	segmentTimeoutFiles.lookup = l
	segmentTimeoutFiles.mu.Unlock()
}

// bloemSegmentWaitTimeout is playback.SegmentWaitTimeoutHook. It notes one
// failure of the session's file and, off the request path, checks the file's
// folder, which is marked only when it is unreachable or empty.
func bloemSegmentWaitTimeout(ctx context.Context, mediaFileID int, inputPath string) {
	tracker := storagetrouble.Default()
	if tracker == nil || mediaFileID <= 0 || inputPath == "" {
		return
	}
	tracker.RecordFileFailure(mediaFileID, inputPath)
	segmentTimeoutFiles.mu.RLock()
	lookup := segmentTimeoutFiles.lookup
	segmentTimeoutFiles.mu.RUnlock()
	if lookup == nil {
		return
	}
	if _, running := segmentTimeoutChecks.inFlight.LoadOrStore(mediaFileID, struct{}{}); running {
		return
	}
	segmentTimeoutChecks.wg.Add(1)
	go func(ctx context.Context) {
		defer segmentTimeoutChecks.wg.Done()
		defer segmentTimeoutChecks.inFlight.Delete(mediaFileID)
		ctx, cancel := context.WithTimeout(ctx, storageTroubleJobTimeout)
		defer cancel()
		file, err := lookup.GetByID(ctx, mediaFileID)
		if err != nil || file == nil || file.FilePath != inputPath {
			return
		}
		bloemStorageTrouble.report(ctx, storageTroubleCheck, file, "")
	}(context.WithoutCancel(ctx))
}
