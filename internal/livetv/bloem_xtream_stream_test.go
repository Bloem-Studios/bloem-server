package livetv

import (
	"context"
	"testing"
)

type recordingPlaybackBridge struct {
	lastReq LiveStreamRequest
}

func (b *recordingPlaybackBridge) StartLiveStream(_ context.Context, req LiveStreamRequest) (string, string, error) {
	b.lastReq = req
	return "play-1", PublicLiveHLSPath("play-1"), nil
}

func (b *recordingPlaybackBridge) StopLiveStream(context.Context, string) error {
	return nil
}

func TestStartChannelSessionXtreamPlansCopyFirst(t *testing.T) {
	store := newMemoryStore()
	tuner, err := store.CreateTuner(context.Background(), &Tuner{
		ID:         "tuner-xtream",
		Type:       TunerTypeXtream,
		DeviceID:   "tuner-xtream",
		BaseURL:    "https://provider.invalid",
		TunerCount: 2,
		Status:     "ready",
	})
	if err != nil {
		t.Fatalf("CreateTuner: %v", err)
	}
	if err := store.ReplaceChannelsForTuner(context.Background(), tuner.ID, []Channel{{
		ID:        "ch-xtream",
		TunerID:   tuner.ID,
		Number:    "42",
		Name:      "IPTV News",
		Enabled:   true,
		StreamURL: "xtream://" + tuner.ID + "/42",
	}}); err != nil {
		t.Fatalf("ReplaceChannelsForTuner: %v", err)
	}

	bridge := &recordingPlaybackBridge{}
	svc := NewServiceWithStore(store)
	svc.SetPlaybackBridge(bridge)

	browserCaps := ClientCapabilities{
		CodecsVideo:   []string{"h264", "vp9"},
		CodecsAudio:   []string{"aac", "opus"},
		MaxResolution: "1080p",
	}
	session, err := svc.StartChannelSession(context.Background(), "ch-xtream", 1, "prof-1", browserCaps)
	if err != nil {
		t.Fatalf("StartChannelSession: %v", err)
	}
	if bridge.lastReq.OpenMPEGTS == nil {
		t.Fatal("expected Xtream channel opener to be attached")
	}
	if bridge.lastReq.Plan.VideoCodec != "copy" || bridge.lastReq.Plan.AudioCodec != "copy" {
		t.Fatalf("Xtream plan = %+v, want copy/copy", bridge.lastReq.Plan)
	}
	if session.Transport != "hls" || session.Note != "" {
		t.Fatalf("session transport=%q note=%q, want hls with empty note", session.Transport, session.Note)
	}

	// Explicit downscale cap still requests video transcoding and sets the note.
	downscaleCaps := ClientCapabilities{
		CodecsVideo:   []string{"h264"},
		CodecsAudio:   []string{"aac"},
		MaxResolution: "720p",
	}
	session2, err := svc.StartChannelSession(context.Background(), "ch-xtream", 1, "prof-2", downscaleCaps)
	if err != nil {
		t.Fatalf("StartChannelSession downscale: %v", err)
	}
	if bridge.lastReq.Plan.VideoCodec != "h264" || bridge.lastReq.Plan.MaxResolution != "720p" {
		t.Fatalf("downscaled Xtream plan = %+v, want h264@720p", bridge.lastReq.Plan)
	}
	if bridge.lastReq.Plan.AudioCodec != "copy" {
		t.Fatalf("downscaled Xtream audio = %q, want copy", bridge.lastReq.Plan.AudioCodec)
	}
	if session2.Note == "" {
		t.Fatal("expected transcode note when video transcoding is requested")
	}
}
