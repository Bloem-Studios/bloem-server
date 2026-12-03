package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// A file under a library's fallback root (fallbackroots) is a hidden second
// copy of an item. While the item's primary plays, the copy is no version,
// alternate or default (catalog.HideFallbackVersionsFor). When the primary
// cannot be played, because it is missing or its storage is in trouble
// (bloem_storage_preflight.go), the v3 start and replan play the copy in its
// place. The hooks in playback_v3.go call the functions below.

// bloemFallbackFor finds the copy to play when requested cannot be played:
// requested's siblings under a fallback root that are present and that the
// viewer may play (filter, the same per-file checks findAlternateFiles
// applies), preflighted in order. It returns the first that passes. When none
// does, it returns nil and the preflight error of a copy that failed, one
// whose storage is unavailable first, or nil when there is no copy at all.
//
// It cannot use findAlternateFiles: that hides the copies while requested
// still reads as a present, healthy primary, which it does until the failure
// that brought the caller here is recorded and read back. The edition and
// presentation-group match of findAlternateFiles is left out on purpose, as a
// copy may be filed under another edition or group; for a multipart item
// only the copy of the same part is taken.
func (h *PlaybackHandler) bloemFallbackFor(ctx context.Context, requested *models.MediaFile, filter catalog.AccessFilter) (*models.MediaFile, error) {
	candidates := h.bloemFallbackCandidates(ctx, requested, filter)
	var candidateErr error
	for _, candidate := range candidates {
		file := h.ensurePlaybackProbe(ctx, candidate)
		// The copy was authorized on its stored resolution, which its first
		// probe can fill in above the viewer's ceiling.
		if !catalog.FileAllowedByAccess(file, filter) {
			continue
		}
		if err := preflightPlaybackFile(ctx, file, h.MissingMarker, h.EventsHub); err != nil {
			if candidateErr == nil || isPlaybackFileUnavailable(err) {
				candidateErr = err
			}
			continue
		}
		return file, nil
	}
	return nil, candidateErr
}

// bloemFallbackCandidates lists requested's copies bloemFallbackFor tries,
// in its order: siblings under a fallback root that are present and that the
// viewer may play, of the same part, a copy of the same edition first. It
// reads the catalog only and never touches the storage.
func (h *PlaybackHandler) bloemFallbackCandidates(ctx context.Context, requested *models.MediaFile, filter catalog.AccessFilter) []*models.MediaFile {
	roots := fallbackroots.Default()
	versions := h.playbackVersionFiles()
	if roots == nil || requested == nil || versions == nil {
		return nil
	}
	var files []*models.MediaFile
	var err error
	if requested.EpisodeID != "" {
		files, err = versions.GetByEpisodeID(ctx, requested.EpisodeID)
	} else {
		files, err = versions.GetByContentID(ctx, requested.ContentID)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not list the fallback copies of an unplayable file", logComponentKey, playbackLogValueV3, "file_id", requested.ID, "error", err)
		return nil
	}
	candidates := make([]*models.MediaFile, 0, len(files))
	for _, f := range files {
		if f == nil || f.ID == requested.ID || f.MissingSince != nil || !roots.IsFallback(f.FilePath) ||
			!catalog.FileAllowedByAccess(f, filter) {
			continue
		}
		if requested.PresentationPartTotal > 1 && f.PresentationPartIndex != requested.PresentationPartIndex {
			continue
		}
		candidates = append(candidates, f)
	}
	// A copy of the same edition first.
	slices.SortStableFunc(candidates, func(a, b *models.MediaFile) int {
		return bloemBoolRank(a.EditionKey != requested.EditionKey) - bloemBoolRank(b.EditionKey != requested.EditionKey)
	})
	return candidates
}

// bloemLoadAuthorizedStartFileV3 is loadAuthorizedFile for the file a start
// names. Silo refuses a file marked missing there, before the preflight that
// plays a fallback copy in its place, so a start from a cached file ID
// (continue watching, a deep link) would end in a 404 while the copy plays.
// A missing file with a copy the viewer may play passes instead, when it
// passes every other check loadAuthorizedFile makes; its preflight then
// fails as missing and the start plays the copy (bloemStartPreflightV3). A
// missing file without such a copy keeps Silo's answer.
func (h *PlaybackHandler) bloemLoadAuthorizedStartFileV3(r *http.Request, fileID int) (*models.MediaFile, error) {
	file, err := h.loadAuthorizedFile(r, fileID)
	if !errors.Is(err, catalog.ErrItemNotFound) || fallbackroots.Default() == nil || h.fileResolver == nil {
		return file, err
	}
	missing, lookupErr := h.fileResolver.GetByID(r.Context(), fileID)
	if lookupErr != nil || missing == nil || missing.MissingSince == nil {
		return file, err
	}
	present := *missing
	present.MissingSince = nil
	if _, authErr := h.loadAuthorizedFileFrom(r, bloemOneFileResolver{file: &present}, fileID); authErr != nil {
		return file, err
	}
	if len(h.bloemFallbackCandidates(r.Context(), missing, requestAccessFilter(r))) == 0 {
		return file, err
	}
	return missing, nil
}

// bloemOneFileResolver answers one file, so loadAuthorizedFileFrom checks it
// as it stands.
type bloemOneFileResolver struct{ file *models.MediaFile }

func (r bloemOneFileResolver) GetByID(context.Context, int) (*models.MediaFile, error) {
	return r.file, nil
}

func bloemBoolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// bloemFallbackApplies reports whether a preflight failure is one a fallback
// copy stands in for: the file is missing or its storage is unavailable. A
// request that ended or any other failure keeps Silo's answer.
func bloemFallbackApplies(err error) bool {
	return isPlaybackFileMissing(err) || isPlaybackFileUnavailable(err)
}

// bloemUnplayableError is the failure to answer when no copy played: a
// missing file whose copy's storage is unavailable may play again once the
// storage is back, so it is unavailable rather than missing.
func bloemUnplayableError(err, candidateErr error) error {
	if isPlaybackFileMissing(err) && isPlaybackFileUnavailable(candidateErr) {
		return candidateErr
	}
	return err
}

// bloemPreflightOperationError is playbackPreflightOperationError with the
// retryable 503 source_unavailable (Retry-After 5) for a file whose storage
// is unavailable, where Silo answers 500.
func bloemPreflightOperationError(err error) error {
	if !isPlaybackFileMissing(err) && isPlaybackFileUnavailable(err) {
		return playbackSourceUnavailableOperationError()
	}
	return playbackPreflightOperationError(err)
}

// bloemSourceAccessAPIError is the error of a sidecar route (the subtitle
// fonts) whose source failed its preflight other than as missing: the
// retryable 503 source_unavailable for a file whose storage is unavailable,
// and Silo's 500 otherwise.
func bloemSourceAccessAPIError(err error) *APIError {
	if isPlaybackFileUnavailable(err) {
		failure := apiError(http.StatusServiceUnavailable, playbackSourceUnavailableCode, playbackSourceUnavailableMessage)
		failure.RetryAfter = playbackSourceRetryAfterSeconds
		return failure
	}
	return apiError(http.StatusInternalServerError, "internal_error", "Failed to access source media file")
}

// bloemStartFallbackV3 is the copy a start plays in place of failed.
type bloemStartFallbackV3 struct {
	failed, file *models.MediaFile
}

// bloemStartPreflightV3 is the start's preflight of file. A file that passes
// returns nil. A missing or unavailable file with a copy that passes returns
// the copy, which apply switches the start to. Otherwise it returns the
// start's error: Silo's, or the 503 for an unavailable source.
func (h *PlaybackHandler) bloemStartPreflightV3(r *http.Request, file *models.MediaFile) (*bloemStartFallbackV3, error) {
	err := preflightPlaybackFile(r.Context(), file, h.MissingMarker, h.EventsHub)
	if err == nil {
		return nil, nil
	}
	if !bloemFallbackApplies(err) {
		return nil, bloemPreflightOperationError(err)
	}
	fallback, candidateErr := h.bloemFallbackFor(r.Context(), file, requestAccessFilter(r))
	if fallback == nil {
		return nil, bloemPreflightOperationError(bloemUnplayableError(err, candidateErr))
	}
	slog.InfoContext(r.Context(), "playing the fallback copy of an unplayable file", logComponentKey, playbackLogValueV3,
		"file_id", file.ID, "fallback_file_id", fallback.ID, "missing", isPlaybackFileMissing(err))
	return &bloemStartFallbackV3{failed: file, file: fallback}, nil
}

// apply switches the start from effectiveFile to the copy when the copy
// stands in for it, and moves the audio track and the request's subtitle
// onto the copy: the audio from effectiveFile, the subtitle, which the
// request names on requestedFile, from there. A subtitle the copy lacks is
// dropped with a warning; subtitles never refuse the start. A nil fallback,
// or one for another file, leaves everything as it is.
func (f *bloemStartFallbackV3) apply(ctx context.Context, h *PlaybackHandler, requestedFile, effectiveFile *models.MediaFile, audioIndex int, req *playback.StartRequestV3, warnings *[]playback.DegradationWarningV3) (*models.MediaFile, int) {
	if f == nil || effectiveFile == nil || effectiveFile.ID != f.failed.ID {
		return effectiveFile, audioIndex
	}
	audioIndex = remapAudioIndexV3(effectiveFile, f.file, audioIndex)
	dropped, err := h.remapSubtitleSelectionV3(ctx, requestedFile, f.file, req)
	if err != nil {
		req.SubtitleTrackIndex, req.SubtitleTrackID = nil, ""
		dropped = true
	}
	if dropped {
		*warnings = append(*warnings, playback.SubtitleTrackUnavailableWarningV3())
	}
	return f.file, audioIndex
}

// bloemReplanSourceV3 is what a replan's preflight needs to move the session
// to another file.
type bloemReplanSourceV3 struct {
	// requested is the edition the viewer asked for; requestedResolved
	// reports that it loaded as itself.
	requested         *models.MediaFile
	requestedResolved bool
	// desired is the viewer's track intent, nil when none is stored.
	desired *playback.DesiredTracksV3
	// start is the replan's request, in the failing file's track terms.
	start            *playback.StartRequestV3
	subtitleDegraded *bool
}

// bloemReplanPreflightV3 is the replan's preflight of the effective file. A
// file that passes is returned as it is. A missing or unavailable file moves
// the replan: from a fallback copy back to the requested primary when that
// plays again, else to a copy of the file that passes, with the tracks moved
// as an intent change moves them. A seek-scoped replan moves too: Silo keeps
// a seek on the version it plays, and the copy and its primary are the same
// content, so the seek position stays valid; a seek reanchor that moved then
// plans afresh (the hook in executeReplanV3), as its frozen recipe names the
// failed file. No other version is ever tried here. When nothing plays, an
// unavailable source is a dependency that is down, which decides no replan
// and is retried; anything else is Silo's terminal.
func (h *PlaybackHandler) bloemReplanPreflightV3(r *http.Request, file *models.MediaFile, in bloemReplanSourceV3) (*models.MediaFile, *transportErrorV3) {
	ctx := r.Context()
	err := preflightPlaybackFile(ctx, file, h.MissingMarker, h.EventsHub)
	if err == nil {
		return file, nil
	}
	if bloemFallbackApplies(err) {
		if h.bloemReturnsToRequestedV3(ctx, file, in) && h.bloemMoveReplanTracksV3(ctx, file, in.requested, in) {
			return in.requested, nil
		}
		fallback, candidateErr := h.bloemFallbackFor(ctx, file, requestAccessFilter(r))
		if fallback != nil && h.bloemMoveReplanTracksV3(ctx, file, fallback, in) {
			slog.InfoContext(ctx, "replanning onto the fallback copy of an unplayable file", logComponentKey, playbackLogValueV3,
				"file_id", file.ID, "fallback_file_id", fallback.ID, "missing", isPlaybackFileMissing(err))
			return fallback, nil
		}
		err = bloemUnplayableError(err, candidateErr)
	}
	if !isPlaybackFileMissing(err) && isPlaybackFileUnavailable(err) {
		return file, &transportErrorV3{reason: playbackSourceUnavailableCode, message: playbackSourceUnavailableMessage, retryable: true, dependencyUnavailable: true, cause: err}
	}
	return file, &transportErrorV3{reason: "source_unavailable", message: "The effective media source is unavailable.", cause: err}
}

// bloemReturnsToRequestedV3 reports whether a replan whose fallback copy
// failed may go back to the requested primary: it loaded as itself, is no
// copy, and passes its preflight.
func (h *PlaybackHandler) bloemReturnsToRequestedV3(ctx context.Context, failed *models.MediaFile, in bloemReplanSourceV3) bool {
	roots := fallbackroots.Default()
	if roots == nil || !in.requestedResolved || in.requested == nil || in.requested.ID == failed.ID ||
		!roots.IsFallback(failed.FilePath) || roots.IsFallback(in.requested.FilePath) {
		return false
	}
	return preflightPlaybackFile(ctx, in.requested, h.MissingMarker, h.EventsHub) == nil
}

// bloemMoveReplanTracksV3 moves the replan's request from one file to
// another the way an intent change moves it: through the viewer's stored
// intent when there is one, else by remapping the selection. A subtitle that
// cannot move is dropped with a warning; an audio selection that cannot move
// keeps the replan off the file.
func (h *PlaybackHandler) bloemMoveReplanTracksV3(ctx context.Context, from, to *models.MediaFile, in bloemReplanSourceV3) bool {
	candidate := *in.start
	var dropped bool
	var err error
	if in.desired != nil {
		dropped, err = h.applyDesiredTracksV3(ctx, in.desired, to, &candidate)
	} else {
		err = remapAudioSelectionV3(from, to, &candidate)
		if err == nil && (candidate.SubtitleTrackIndex != nil || candidate.SubtitleTrackID != "") {
			dropped, err = h.remapSubtitleSelectionV3(ctx, from, to, &candidate)
		}
	}
	if err != nil {
		candidate = *in.start
		if remapAudioSelectionV3(from, to, &candidate) != nil {
			return false
		}
		candidate.SubtitleTrackIndex, candidate.SubtitleTrackID = nil, ""
		dropped = true
	}
	candidate.FileID = to.ID
	*in.start = candidate
	if dropped {
		*in.subtitleDegraded = true
	}
	return true
}

// bloemPreferenceFile is the file a start may save as the series or movie
// version preference: never a fallback copy, which plays only while the
// primary cannot. nil saves nothing.
func bloemPreferenceFile(file *models.MediaFile) *models.MediaFile {
	if roots := fallbackroots.Default(); file != nil && roots != nil && roots.IsFallback(file.FilePath) {
		return nil
	}
	return file
}
