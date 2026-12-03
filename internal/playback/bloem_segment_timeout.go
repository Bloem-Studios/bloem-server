package playback

import (
	"context"
	"net/http"
	"strings"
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

// StalledInputHeader is set to "1" on a transcode node's segment response when
// that request's wait saw the encoder produce nothing, as the hook above would
// have been told. A transcode node keeps no storage trouble state, so the core
// that relays the segment hears the signal from it and corroborates it there.
// The core removes it before answering the client.
const StalledInputHeader = "X-Bloem-Transcode-Input-Stalled"

type stalledInputHeaderKey struct{}

// ReportStalledInput wraps a transcode node's handler so a segment request
// whose wait sees the encoder stall answers with StalledInputHeader.
func ReportStalledInput(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/segment/") {
			r = r.WithContext(context.WithValue(r.Context(), stalledInputHeaderKey{}, w.Header()))
		}
		next.ServeHTTP(w, r)
	})
}

// noteSegmentWaitTimeout reports a segment wait of session that ended without
// the segment, given the decision made before the wait. Only a wait on a
// running, not restarting encode with a manifest whose output did not advance
// and is stale, from the current generation, counts.
func noteSegmentWaitTimeout(ctx context.Context, session *TranscodeSession, decision SegmentRecoveryDecision) {
	hook := SegmentWaitTimeoutHook
	header, _ := ctx.Value(stalledInputHeaderKey{}).(http.Header)
	if (hook == nil && header == nil) || !decision.Wait {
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
	// A node's transcode may not know its catalog file (a fresh start carries
	// none); the core names it from its own session.
	if header != nil {
		header.Set(StalledInputHeader, "1")
	}
	opts := session.Opts()
	if hook == nil || opts.MediaFileID <= 0 || opts.InputPath == "" {
		return
	}
	hook(ctx, opts.SessionID, opts.MediaFileID, opts.InputPath)
}
