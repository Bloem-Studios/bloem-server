package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/access"

	"github.com/go-chi/chi/v5"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/livetv"
	"github.com/Silo-Server/silo-server/internal/livetv/gracenote"
	"github.com/Silo-Server/silo-server/internal/livetv/schedulesdirect"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/streamtoken"
)

// LiveTVHandler exposes Live TV / OTA / DVR APIs under /api/bloem/v2/livetv.
type LiveTVHandler struct {
	service               *livetv.Service
	PrimaryProfileChecker apimw.PrimaryProfileChecker
	// JWTSecret signs the stream token appended to the returned HLS URL, so the
	// native player fetching it carries a session-bound credential instead of the
	// app's rotating access token. Empty disables legacy minting; the native
	// handler refuses session creation without a signing key.
	JWTSecret string
	native    bool
}

// canManageOtherViewers keeps household profiles scoped to their own sessions
// and DVR entries. An unresolved profile never receives an ownership override.
func (h *LiveTVHandler) canManageOtherViewers(r *http.Request) bool {
	if !apimw.IsAdmin(r.Context()) {
		return false
	}
	profileID := apimw.GetProfileID(r.Context())
	if profileID == "" {
		profileID = r.Header.Get("X-Profile-Id")
	}
	if profileID == "" {
		return true
	}
	if h.PrimaryProfileChecker == nil {
		return false
	}
	primary, found, err := h.PrimaryProfileChecker(r.Context(), apimw.GetUserID(r.Context()), profileID)
	return err == nil && found && primary
}

func NewLiveTVHandler(service *livetv.Service) *LiveTVHandler {
	if service == nil {
		return nil
	}
	return &LiveTVHandler{service: service}
}

// signLiveStreamToken mints a stream token bound to the delivery ID that appears
// in the live HLS URL's path. The middleware authorizes only when the signature
// names that same ID, so the token is useless against any other session.
//
// Identity claims ride along as lookup keys, matching how the VOD tokens carry
// them; authorization itself comes from the session binding, never from these.
func (h *LiveTVHandler) signLiveStreamToken(deliveryID string, userID int, profileID string) string {
	if h.JWTSecret == "" || deliveryID == "" {
		return ""
	}
	claims := streamtoken.Claims{
		SessionID: deliveryID,
		UserID:    userID,
		ProfileID: profileID,
	}
	if h.native {
		claims.PlayMethod = BloemLiveHLSStreamPurpose
	}
	token, err := streamtoken.Sign(claims, h.JWTSecret, playback.MaxTokenTTL)
	if err != nil {
		slog.Warn("sign live stream token failed", "error", err, "playback_session_id", deliveryID)
		return ""
	}
	return token
}

func (h *LiveTVHandler) HandleListTuners(w http.ResponseWriter, r *http.Request) {
	tuners, err := h.service.ListTuners(r.Context())
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if tuners == nil {
		tuners = []livetv.Tuner{}
	}
	writeJSON(w, http.StatusOK, struct {
		Tuners []livetv.Tuner `json:"tuners"`
	}{Tuners: tuners})
}

func (h *LiveTVHandler) HandleAddTuner(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var body livetv.AddTunerInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if body.Type == livetv.TunerTypeXtream {
		writeError(w, http.StatusBadRequest, "invalid_argument", "use the dedicated Xtream provider endpoint")
		return
	}
	tuner, err := h.service.AddTuner(r.Context(), body)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, tuner)
}

func (h *LiveTVHandler) HandleDiscoverTuners(w http.ResponseWriter, r *http.Request) {
	var body livetv.DiscoverTunersRequest
	if r.Body != nil {
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		if err := dec.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
			return
		}
	}
	result, err := h.service.DiscoverTuners(r.Context(), body)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *LiveTVHandler) HandleDeleteTuner(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteTuner(r.Context(), chi.URLParam(r, "tunerId")); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *LiveTVHandler) HandleScanTuner(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "tunerId")
	if err := h.service.ScanTuner(r.Context(), id); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	tuners, err := h.service.ListTuners(r.Context())
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	for i := range tuners {
		if tuners[i].ID == id {
			writeJSON(w, http.StatusOK, tuners[i])
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "scanned"})
}

func (h *LiveTVHandler) HandleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := h.service.ListChannels(r.Context(), r.URL.Query().Get("tuner_id"))
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if channels == nil {
		channels = []livetv.Channel{}
	}
	publicChannels := make([]livetv.ChannelResponse, 0, len(channels))
	for _, channel := range channels {
		publicChannels = append(publicChannels, channel.ClientResponse())
	}
	writeJSON(w, http.StatusOK, livetv.ChannelsResponse{Channels: publicChannels})
}

func (h *LiveTVHandler) HandlePatchChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled        *bool   `json:"enabled"`
		NumberOverride *string `json:"number_override"`
		GuideStationID *string `json:"guide_station_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	channel, err := h.service.PatchChannel(r.Context(), chi.URLParam(r, "channelId"), livetv.ChannelPatch{
		Enabled:        body.Enabled,
		NumberOverride: body.NumberOverride,
		GuideStationID: body.GuideStationID,
	})
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, channel)
}

func (h *LiveTVHandler) HandleListChannelHealth(w http.ResponseWriter, r *http.Request) {
	channels := h.service.ChannelHealthSnapshot()
	if channels == nil {
		channels = map[string]livetv.ChannelHealth{}
	}
	writeJSON(w, http.StatusOK, livetv.ChannelHealthListResponse{Channels: channels})
}

func (h *LiveTVHandler) HandleProbeChannel(w http.ResponseWriter, r *http.Request) {
	channelID := strings.TrimSpace(chi.URLParam(r, "id"))
	if channelID == "" {
		channelID = strings.TrimSpace(chi.URLParam(r, "channelId"))
	}
	result, err := h.service.ProbeChannel(r.Context(), channelID)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *LiveTVHandler) HandleListGuideSources(w http.ResponseWriter, r *http.Request) {
	sources, err := h.service.ListGuideSources(r.Context())
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if sources == nil {
		sources = []livetv.GuideSource{}
	}
	writeJSON(w, http.StatusOK, struct {
		GuideSources []livetv.GuideSource `json:"guide_sources"`
	}{GuideSources: sources})
}

func (h *LiveTVHandler) HandleLookupSchedulesDirectLineups(w http.ResponseWriter, r *http.Request) {
	var body livetv.SchedulesDirectLineupsRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	lineups, err := h.service.ListSchedulesDirectLineups(r.Context(), body)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if lineups == nil {
		lineups = []schedulesdirect.LineupOption{}
	}
	writeJSON(w, http.StatusOK, struct {
		Lineups []schedulesdirect.LineupOption `json:"lineups"`
	}{Lineups: lineups})
}

func (h *LiveTVHandler) HandleLookupXMLSyncLineups(w http.ResponseWriter, r *http.Request) {
	var body livetv.XMLSyncLineupsRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	lineups, err := h.service.ListXMLSyncLineups(r.Context(), body)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if lineups == nil {
		lineups = []gracenote.LineupOption{}
	}
	writeJSON(w, http.StatusOK, struct {
		Lineups []gracenote.LineupOption `json:"lineups"`
	}{Lineups: lineups})
}

func (h *LiveTVHandler) HandleCreateGuideSource(w http.ResponseWriter, r *http.Request) {
	var source livetv.GuideSource
	if err := json.NewDecoder(r.Body).Decode(&source); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	created, err := h.service.CreateGuideSource(r.Context(), &source)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *LiveTVHandler) HandleUpdateGuideSource(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		Type        *string            `json:"type"`
		Priority    *int               `json:"priority"`
		Enabled     *bool              `json:"enabled"`
		DisplayName *string            `json:"display_name"`
		Config      *map[string]string `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	id := chi.URLParam(r, "sourceId")
	sources, err := h.service.ListGuideSources(r.Context())
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	var existing *livetv.GuideSource
	for i := range sources {
		if sources[i].ID == id {
			existing = &sources[i]
			break
		}
	}
	if existing == nil {
		writeLiveTVRequestError(w, r, livetv.ErrNotFound)
		return
	}
	merged := *existing
	if patch.Type != nil {
		merged.Type = *patch.Type
	}
	if patch.Priority != nil {
		merged.Priority = *patch.Priority
	}
	if patch.Enabled != nil {
		merged.Enabled = *patch.Enabled
	}
	if patch.DisplayName != nil {
		merged.DisplayName = *patch.DisplayName
	}
	if patch.Config != nil {
		merged.Config = *patch.Config
	}
	updated, err := h.service.UpdateGuideSource(r.Context(), &merged)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *LiveTVHandler) HandleDeleteGuideSource(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteGuideSource(r.Context(), chi.URLParam(r, "sourceId")); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *LiveTVHandler) HandleSyncGuideSource(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "sourceId")
	if err := h.service.SyncGuideSource(r.Context(), id); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	sources, err := h.service.ListGuideSources(r.Context())
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	for i := range sources {
		if sources[i].ID == id {
			writeJSON(w, http.StatusOK, sources[i])
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "ready"})
}

func (h *LiveTVHandler) HandleListGuide(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var channelIDs []string
	if raw := strings.TrimSpace(q.Get("channels")); raw != "" {
		seen := map[string]struct{}{}
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			channelIDs = append(channelIDs, part)
		}
	}
	start, err := parseOptionalTime(q.Get("start"), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_start", "start must be RFC3339")
		return
	}
	end, err := parseOptionalTime(q.Get("end"), start.Add(12*time.Hour))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_end", "end must be RFC3339")
		return
	}
	programs, err := h.service.ListGuide(r.Context(), channelIDs, start, end)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if programs == nil {
		programs = []livetv.Program{}
	}
	writeJSON(w, http.StatusOK, livetv.GuideResponse{Programs: programs, Start: start, End: end})
}

func (h *LiveTVHandler) HandleSearchGuide(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	from, err := parseOptionalTime(q.Get("from"), time.Time{})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_from", "from must be RFC3339")
		return
	}
	to, err := parseOptionalTime(q.Get("to"), time.Time{})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_to", "to must be RFC3339")
		return
	}
	limit := 0
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, convErr := strconv.Atoi(rawLimit)
		if convErr != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		limit = parsed
	}
	programs, err := h.service.SearchGuide(r.Context(), query, from, to, limit)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if programs == nil {
		programs = []livetv.Program{}
	}
	writeJSON(w, http.StatusOK, livetv.GuideSearchResponse{Programs: programs, Query: query})
}

func (h *LiveTVHandler) HandleGetProgram(w http.ResponseWriter, r *http.Request) {
	program, err := h.service.GetProgram(r.Context(), chi.URLParam(r, "programId"))
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, program)
}

func (h *LiveTVHandler) HandleStartChannelSession(w http.ResponseWriter, r *http.Request) {
	if h.native && h.JWTSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Live TV delivery signing is unavailable")
		return
	}
	if scope, ok := access.GetScope(r.Context()); !ok || !scope.PlaybackAllowed {
		writeError(w, http.StatusForbidden, "playback_forbidden", "Playback has not been granted")
		return
	}
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	caps, err := decodeLiveTVClientCapabilities(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	session, err := h.service.StartChannelSession(r.Context(), chi.URLParam(r, "channelId"), userID, profileID, caps)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	ticket := session.PlaybackSessionID
	if ticket == "" {
		ticket = session.ID
	}
	hlsURL := session.HLSURL
	if h.native {
		hlsURL = h.bloemSessionDeliveryURL(session, userID, profileID)
	} else if !livetv.IsClientSafePlayURL(hlsURL) {
		// Never return raw tuner URLs — clients play via the authenticated proxy.
		hlsURL = livetv.PublicSessionStreamPath(session.ID)
	}
	// Hand back a self-authorizing URL. The client passes this straight to a
	// native player that cannot set headers or refresh a token, so the credential
	// has to be in the URL and has to outlive the app's access token.
	if deliveryID, ok := livetv.LiveHLSDeliveryID(hlsURL); !h.native && ok {
		hlsURL = appendStreamToken(hlsURL, h.signLiveStreamToken(deliveryID, userID, profileID))
	}
	transport := session.Transport
	if transport == "" {
		transport = "mpegts"
	}
	writeJSON(w, http.StatusCreated, livetv.SessionStartResponse{
		SessionID:      session.ID,
		PlaybackTicket: ticket,
		HLSURL:         hlsURL,
		StreamURL:      hlsURL,
		Transport:      transport,
		Note:           session.Note,
	})
}

// decodeLiveTVClientCapabilities reads the optional capability envelope from a
// session start request. The body stays optional: clients released before
// capability reporting send nothing, and those are native players that already
// decode the broadcast codecs, so an empty value means "copy the streams".
func decodeLiveTVClientCapabilities(r *http.Request) (livetv.ClientCapabilities, error) {
	var caps livetv.ClientCapabilities
	if r.Body == nil {
		return caps, nil
	}
	// Bound the body: capability lists are small and this endpoint is reachable
	// by any signed-in profile.
	body, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		return caps, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return caps, nil
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		return livetv.ClientCapabilities{}, err
	}
	return caps, nil
}

// HandleSessionStream proxies the upstream tuner for an owned active session.
func (h *LiveTVHandler) HandleSessionStream(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	session, err := h.service.GetSessionForViewer(r.Context(), sessionID, userID, profileID, enforceOwner)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if session.Status != "active" {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	upstream, err := h.service.ResolveSessionUpstreamURL(r.Context(), sessionID)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if err := h.service.TouchSession(r.Context(), sessionID); err != nil {
		slog.WarnContext(r.Context(), "livetv touch session failed",
			"session_id", sessionID, "error", err)
	}
	w.Header().Set("Content-Type", "video/mp2t")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	// One request streams for the whole view, so renew the lease while copying
	// and stop pulling from the tuner if the session is released meanwhile.
	streamCtx, stopLease, err := h.service.HoldSessionLease(r.Context(), sessionID)
	defer stopLease()
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if h.serveXtreamSession(w, streamCtx, sessionID, upstream) {
		return
	}
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, upstream, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "failed to open upstream")
		return
	}
	// Long-lived MPEG-TS proxy — no overall Client.Timeout.
	resp, err := livetv.NewStreamHTTPClient().Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", "upstream fetch failed")
		return
	}
	defer resp.Body.Close() //nolint:errcheck // response-body close cannot affect the completed request
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, "upstream_error", fmt.Sprintf("upstream status %d", resp.StatusCode))
		return
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, resp.Body); err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(r.Context(), "livetv session stream copy ended", "session_id", sessionID, "error", err)
	}
}

// HandleSessionHeartbeat keeps an owned session's tuner claimed while a client
// still has the player open, including while paused (no segment fetches).
func (h *LiveTVHandler) HandleSessionHeartbeat(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	session, err := h.service.GetSessionForViewer(r.Context(), sessionID, userID, profileID, enforceOwner)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if session.Status != "active" {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if err := h.service.TouchSession(r.Context(), sessionID); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *LiveTVHandler) HandleReleaseSession(w http.ResponseWriter, r *http.Request) {
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	// Admins may release any session (tuner capacity recovery); everyone else
	// may only release sessions they own.
	enforceOwner := !h.canManageOtherViewers(r)
	session, err := h.service.ReleaseSession(
		r.Context(),
		chi.URLParam(r, "sessionId"),
		userID,
		profileID,
		enforceOwner,
	)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (h *LiveTVHandler) HandleListRecordings(w http.ResponseWriter, r *http.Request) {
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	recordings, err := h.service.ListRecordings(
		r.Context(), r.URL.Query().Get("status"), userID, profileID, enforceOwner,
	)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if recordings == nil {
		recordings = []livetv.Recording{}
	}
	writeJSON(w, http.StatusOK, livetv.RecordingsResponse{Recordings: recordings})
}

func (h *LiveTVHandler) HandleScheduleRecording(w http.ResponseWriter, r *http.Request) {
	var body livetv.ScheduleRecordingRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	rec, err := h.service.ScheduleRecording(r.Context(), &livetv.Recording{
		ProgramID: body.ProgramID,
		ChannelID: body.ChannelID,
		UserID:    apimw.GetUserID(r.Context()),
		ProfileID: apimw.GetProfileID(r.Context()),
		Start:     body.Start,
		Stop:      body.Stop,
		Title:     body.Title,
	})
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	resp := livetv.ScheduleRecordingResponse{Recording: *rec}
	if conflict, checkErr := h.service.DetectRecordingConflictsExcluding(r.Context(), rec.ChannelID, rec.Start, rec.Stop, rec.ID); checkErr == nil && conflict != nil && conflict.HasConflict {
		resp.ConflictWarning = conflict.ConflictWarning
	} else if checkErr != nil && !errors.Is(checkErr, livetv.ErrNotFound) {
		slog.WarnContext(r.Context(), "livetv recording conflict check failed", "recording_id", rec.ID, "error", checkErr)
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *LiveTVHandler) HandleCheckRecordingConflicts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	channelID := strings.TrimSpace(q.Get("channel_id"))
	if channelID == "" {
		writeError(w, http.StatusBadRequest, "invalid_argument", "channel_id is required")
		return
	}
	startRaw := strings.TrimSpace(q.Get("start"))
	if startRaw == "" {
		writeError(w, http.StatusBadRequest, "invalid_start", "start must be RFC3339")
		return
	}
	start, err := time.Parse(time.RFC3339, startRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_start", "start must be RFC3339")
		return
	}
	stopRaw := strings.TrimSpace(q.Get("stop"))
	if stopRaw == "" {
		writeError(w, http.StatusBadRequest, "invalid_stop", "stop must be RFC3339")
		return
	}
	stop, err := time.Parse(time.RFC3339, stopRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_stop", "stop must be RFC3339")
		return
	}
	result, err := h.service.DetectRecordingConflicts(r.Context(), channelID, start, stop)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *LiveTVHandler) HandleCancelRecording(w http.ResponseWriter, r *http.Request) {
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	rec, err := h.service.CancelRecording(
		r.Context(), chi.URLParam(r, "recordingId"), userID, profileID, enforceOwner,
	)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *LiveTVHandler) HandleListSeriesRules(w http.ResponseWriter, r *http.Request) {
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	rules, err := h.service.ListSeriesRules(r.Context(), userID, profileID, enforceOwner)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if rules == nil {
		rules = []livetv.SeriesRule{}
	}
	writeJSON(w, http.StatusOK, livetv.SeriesRulesResponse{SeriesRules: rules})
}

func (h *LiveTVHandler) HandleCreateSeriesRule(w http.ResponseWriter, r *http.Request) {
	var body livetv.CreateSeriesRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	created, err := h.service.CreateSeriesRule(r.Context(), &livetv.SeriesRule{
		SeriesID:   body.SeriesID,
		ChannelID:  body.ChannelID,
		UserID:     apimw.GetUserID(r.Context()),
		ProfileID:  apimw.GetProfileID(r.Context()),
		TitleMatch: body.TitleMatch,
		NewOnly:    body.NewOnly,
		KeepLast:   body.KeepLast,
		Enabled:    enabled,
	})
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *LiveTVHandler) HandleDeleteSeriesRule(w http.ResponseWriter, r *http.Request) {
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	if err := h.service.DeleteSeriesRule(
		r.Context(), chi.URLParam(r, "ruleId"), userID, profileID, enforceOwner,
	); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleLiveHLS serves a remuxed live HLS playlist or segment for a playback
// bridge session. Playlists are rewritten so relative segment URIs carry the
// same auth query (token + profile_id) as the playlist request — required for
// native players that cannot attach Authorization / X-Profile-Id on every fetch.
func (h *LiveTVHandler) HandleLiveHLS(w http.ResponseWriter, r *http.Request) {
	playbackID := chi.URLParam(r, "playbackId")
	name := chi.URLParam(r, "name")
	if name == "" {
		name = "index.m3u8"
	}
	bridge, ok := h.service.PlaybackBridge().(*livetv.HLSBridge)
	if !ok || bridge == nil {
		writeError(w, http.StatusNotFound, "not_found", "live hls not available")
		return
	}
	userID := apimw.GetUserID(r.Context())
	profileID := apimw.GetProfileID(r.Context())
	enforceOwner := !h.canManageOtherViewers(r)
	// A stream token carries no bearer identity on purpose; the viewer middleware
	// resolved a fresh scope from its uid/pid instead. Check ownership against that
	// scope, so a token still has to belong to the session's current owner and a
	// failed scope resolution never degrades into an unowned read.
	if userID == 0 && apimw.IsStreamTokenAuthorized(r.Context()) {
		tokenUser, tokenProfile, ok := apimw.StreamTokenViewer(r)
		if !ok {
			writeLiveTVRequestError(w, r, livetv.ErrNotFound)
			return
		}
		userID, profileID, enforceOwner = tokenUser, tokenProfile, true
	}
	peer, err := h.service.PeerHLSURL(r.Context(), playbackID, userID, profileID, enforceOwner)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if peer != "" {
		serveLiveTVPeer(w, r, peer)
		return
	}
	if err := bridge.Authorize(playbackID, userID, profileID, enforceOwner); err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	// Fetching media is proof the stream is still being watched, so the tuner
	// stays claimed and the stale-session reclaim skips it.
	if err := h.service.TouchSession(r.Context(), playbackID); err != nil {
		slog.WarnContext(r.Context(), "livetv touch session failed",
			"playback_session_id", playbackID, "error", err)
	}
	filePath, err := bridge.ResolvePlaylistFile(playbackID, name)
	if err != nil {
		writeLiveTVRequestError(w, r, err)
		return
	}
	if strings.HasSuffix(strings.ToLower(name), ".m3u8") {
		serveLiveHLSPlaylist(w, r, filePath)
		return
	}
	http.ServeFile(w, r, filePath)
}

func serveLiveHLSPlaylist(w http.ResponseWriter, r *http.Request, filePath string) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "playlist not found")
		return
	}
	query := r.URL.RawQuery
	body := string(raw)
	if query != "" {
		body = rewriteHLSPlaylistAuthQuery(body, query)
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// rewriteHLSPlaylistAuthQuery appends authQuery to relative media URIs in an
// HLS playlist so segment fetches keep token/profile_id query credentials.
func rewriteHLSPlaylistAuthQuery(playlist, authQuery string) string {
	authQuery = strings.TrimPrefix(authQuery, "?")
	if authQuery == "" {
		return playlist
	}
	lines := strings.Split(playlist, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		uri, err := url.Parse(trimmed)
		if err != nil || uri.IsAbs() || uri.Host != "" {
			continue // non-local URLs — leave alone
		}
		base := trimmed
		existingQuery := ""
		if idx := strings.Index(trimmed, "?"); idx >= 0 {
			base = trimmed[:idx]
			existingQuery = trimmed[idx+1:]
		}
		merged := mergeQueryStrings(existingQuery, authQuery)
		lines[i] = base + "?" + merged
	}
	return strings.Join(lines, "\n")
}

func mergeQueryStrings(existing, extra string) string {
	values, err := url.ParseQuery(existing)
	if err != nil {
		values = url.Values{}
	}
	extraValues, err := url.ParseQuery(extra)
	if err != nil {
		return existing
	}
	for key, vals := range extraValues {
		if values.Get(key) == "" {
			for _, v := range vals {
				values.Add(key, v)
			}
		}
	}
	return values.Encode()
}

func parseOptionalTime(raw string, fallback time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return time.Parse(time.RFC3339, raw)
}

// writeLiveTVError answers a Live TV failure without a request at hand. It
// logs an unclassified failure without request context; handlers that have
// the request use writeLiveTVRequestError.
func writeLiveTVError(w http.ResponseWriter, err error) {
	writeLiveTVRequestError(w, nil, err)
}

// writeLiveTVRequestError maps typed Live TV errors to their statuses and
// messages. Anything unclassified — playback-bridge failures carrying an
// ffmpeg stderr tail, tuner URLs, database errors — is logged in full and
// answered with a generic 500, so internal detail never reaches the client.
func writeLiveTVRequestError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, livetv.ErrPeerUnavailable):
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusServiceUnavailable, "dependency_unavailable", "Live TV owner is temporarily unavailable")
	case errors.Is(err, livetv.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, livetv.ErrInvalidArgument):
		writeError(w, http.StatusBadRequest, "invalid_argument", err.Error())
	case errors.Is(err, livetv.ErrLimitExceeded):
		writeError(w, http.StatusConflict, "limit_exceeded", err.Error())
	case errors.Is(err, livetv.ErrNoTuner):
		writeError(w, http.StatusConflict, "no_tuner", err.Error())
	case errors.Is(err, livetv.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, livetv.ErrNotConfigured):
		// As the Xtream provider endpoint answers it: encrypted provider
		// storage, or the Live TV store, is not set up.
		writeError(w, http.StatusServiceUnavailable, "dependency_unavailable", "Live TV storage is unavailable")
	default:
		ctx := context.Background()
		attrs := []any{"component", "livetv", "error", err}
		if r != nil {
			ctx = r.Context()
			attrs = append(attrs, "method", r.Method, "path", r.URL.Path)
		}
		slog.ErrorContext(ctx, "live tv request failed", attrs...)
		writeError(w, http.StatusInternalServerError, "internal_error", "Live TV request failed")
	}
}
