package playback

import (
	"context"
	"time"
)

// SegmentWaitTimeoutHook, when set, is told that a transcode session's segment
// wait timed out with the encoder producing nothing: no segment appeared during
// the wait and the last one is older than the stale-output window. A slow
// encode keeps producing and never reports; a stalled input read does. It
// carries the session id, its catalog file (0 when unknown) and input path,
// runs on the request path and must not block. Bloem wiring sets it
// (2026-12-02 storage fallback).
var SegmentWaitTimeoutHook func(ctx context.Context, sessionID string, mediaFileID int, inputPath string)

// noteSegmentWaitTimeout reports a segment wait of session that ended without
// the segment, given the decision made before the wait. Only a wait on a
// running, not restarting encode with a manifest whose output did not advance
// and is stale, from the current generation, counts.
func noteSegmentWaitTimeout(ctx context.Context, session *TranscodeSession, decision SegmentRecoveryDecision) {
	hook := SegmentWaitTimeoutHook
	if hook == nil || !decision.Wait {
		return
	}
	before := decision.Progress
	if before.Restarting || !before.Running || !before.HasManifest {
		return
	}
	now := time.Now()
	after := session.SegmentProgress(now)
	// Output left by an earlier generation says nothing about this encoder,
	// which may only be starting slowly.
	if progressPredatesGeneration(after) || (!after.GenerationStartedAt.IsZero() && after.LastProducedAt.Before(after.GenerationStartedAt)) {
		return
	}
	if after.Restarting || !after.Running || !after.LastProducedAt.Equal(before.LastProducedAt) ||
		now.Sub(after.LastProducedAt) <= staleProducedWindow(after.SegmentDuration) {
		return
	}
	opts := session.Opts()
	if opts.MediaFileID <= 0 || opts.InputPath == "" {
		return
	}
	hook(ctx, opts.SessionID, opts.MediaFileID, opts.InputPath)
}
