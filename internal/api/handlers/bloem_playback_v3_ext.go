package handlers

import (
	"context"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/playback"
)

func decisionResponseForFeaturesV3(response playback.DecisionResponseV3, features []string) playback.DecisionResponseV3 {
	response.ServerFeatures = playback.ServerFeaturesV3()
	response.NegotiatedClientFeatures = append([]string(nil), features...)
	return response
}

// playbackRequestDeviceIDV3 is the registered device id the starting client
// identified with, from its device header.
func playbackRequestDeviceIDV3(r *http.Request) string {
	return deviceMetadataFromRequest(r).DeviceID
}

// bloemNegotiateClientFeaturesV3 narrows the start request's client features
// to the canonical tokens this server knows.
func (h *PlaybackHandler) bloemNegotiateClientFeaturesV3(ctx context.Context, req *playback.StartRequestV3) {
	req.ClientFeatures = playback.NegotiateClientFeaturesV3(req.ClientFeatures, playback.NativeServerFeaturesV3()...)
	if h != nil && h.NativeVideo != nil && h.NativeVideo.Files != nil {
		if file, err := h.NativeVideo.Files.GetByID(ctx, req.FileID); err == nil && NativeAudioSupported(file) {
			allow := false
			req.AllowAlternateVersions = &allow
		}
	}
}

// bloemCheckStartTranscodingAllowedV3 enforces the per-profile transcoding
// permission before a v3 start creates a session that would transcode. The
// refusal is the terminal Silo's session start answers for the same error.
func (h *PlaybackHandler) bloemCheckStartTranscodingAllowedV3(ctx context.Context, userID int, profileID string, method playback.PlayMethod, transcodeAudio bool) *transportErrorV3 {
	checker, ok := h.sessionMgr.(transcodePermissionChecker)
	if !ok || (method != playback.PlayTranscode && !transcodeAudio) {
		return nil
	}
	if err := checker.CheckTranscodingAllowed(playback.WithLimitProfile(ctx, profileID), userID, method == playback.PlayTranscode); err != nil {
		return sessionStartErrorV3(err)
	}
	return nil
}

// bloemBindPlaybackDeviceV3 records the requesting device on the session:
// remote control (S-5a) resolves the device's advertised command list
// through the session; a missing id is not an error.
func (h *PlaybackHandler) bloemBindPlaybackDeviceV3(r *http.Request, sessionID string) {
	if deviceID := playbackRequestDeviceIDV3(r); deviceID != "" {
		if setter, ok := h.sessionMgr.(interface{ SetDeviceID(string, string) error }); ok {
			_ = setter.SetDeviceID(sessionID, deviceID)
		}
	}
}

// bloemExpiredReplayResponseV3 preserves Bloem's negotiated client features on
// an expired-session replay terminal before Silo's default terminal runs.
func (h *PlaybackHandler) bloemExpiredReplayResponseV3(existing *playback.AttemptRecordV3) (playback.DecisionResponseV3, bool) {
	if h.hasLiveSessionV3(existing.SessionID) {
		return playback.DecisionResponseV3{}, false
	}
	return decisionResponseForFeaturesV3(playback.NewTerminalResponseV3(terminalSessionExpiredV3, "The playback session for this attempt has ended.", true), existing.NormalizedRequest.ClientFeatures), true
}
