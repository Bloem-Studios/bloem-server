package playback

import "context"

// SegmentWaitTimeoutHook, when set, is told that a transcode session's segment
// wait timed out: the input was not read fast enough, which a slow encode
// explains as well as storage that lists its files but will not return their
// data. It carries the session's catalog file (0 when unknown) and input path,
// runs on the request path and must not block. Bloem wiring sets it
// (2026-12-02 storage fallback).
var SegmentWaitTimeoutHook func(ctx context.Context, mediaFileID int, inputPath string)

// noteSegmentWaitTimeout reports one segment wait timeout of session.
func noteSegmentWaitTimeout(ctx context.Context, session *TranscodeSession) {
	hook := SegmentWaitTimeoutHook
	if hook == nil {
		return
	}
	opts := session.Opts()
	if opts.MediaFileID <= 0 || opts.InputPath == "" {
		return
	}
	hook(ctx, opts.MediaFileID, opts.InputPath)
}
