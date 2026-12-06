package handlers

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/naming"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// A file under a library's fallback root (fallbackroots) is a hidden second
// copy of an item. While the item's primary plays, the copy is no version,
// alternate or default (catalog.HideFallbackVersionsFor). When the primary
// cannot be played, because it is missing or its storage is in trouble
// (bloem_storage_preflight.go), the v3 start and replan play the copy in its
// place. The hooks in playback_v3.go call the functions below.

// bloemFallbackFor finds the file to play when failed cannot be played: one
// of its copies, and for a failed copy also the primaries that may stand in
// for it, first (bloemFallbackCandidates). It returns the first that passes
// its preflight; when none does, nil and the error bloemFirstPlayableV3
// reports.
func (h *PlaybackHandler) bloemFallbackFor(ctx context.Context, failed *models.MediaFile, filter catalog.AccessFilter) (*models.MediaFile, error) {
	return h.bloemFirstPlayableV3(ctx, h.bloemFallbackCandidates(ctx, failed, filter), filter, nil)
}

// bloemFirstPlayableV3 preflights candidates in order and returns the first
// that the viewer may play and that passes, and that accept, when set, takes.
// A candidate already known to be in trouble is passed over before it is
// probed, as a probe of hung storage holds the request for its whole timeout.
// When none plays, it returns nil and the preflight error of a candidate that
// failed, one whose storage is unavailable first, or nil when none failed.
func (h *PlaybackHandler) bloemFirstPlayableV3(ctx context.Context, candidates []*models.MediaFile, filter catalog.AccessFilter, accept func(*models.MediaFile) bool) (*models.MediaFile, error) {
	var candidateErr error
	for _, candidate := range candidates {
		if storagetrouble.InTrouble(candidate.ID, candidate.FilePath) {
			candidateErr = bloemCandidateError(candidateErr, newPlaybackSourceUnavailableError())
			continue
		}
		file := h.ensurePlaybackProbe(ctx, candidate)
		// The candidate was authorized on its stored resolution, which its
		// first probe can fill in above the viewer's ceiling.
		if !catalog.FileAllowedByAccess(file, filter) {
			continue
		}
		if err := preflightPlaybackFile(ctx, file, h.MissingMarker, h.EventsHub); err != nil {
			candidateErr = bloemCandidateError(candidateErr, err)
			continue
		}
		if accept == nil || accept(file) {
			return file, nil
		}
	}
	return nil, candidateErr
}

// bloemCandidateError keeps, of two candidates' preflight errors, the one
// whose storage is unavailable, else the first.
func bloemCandidateError(kept, err error) error {
	if kept == nil || (err != nil && isPlaybackFileUnavailable(err)) {
		return err
	}
	return kept
}

// bloemIsFallbackCopy reports whether file lies under a fallback root. It
// reads the in-memory registry only.
func bloemIsFallbackCopy(file *models.MediaFile) bool {
	roots := fallbackroots.Default()
	return roots != nil && file != nil && roots.IsFallback(file.FilePath)
}

// bloemFallbackCandidates lists what bloemFallbackFor tries in requested's
// place, in its order: for a copy, the primaries that may stand in for it
// (bloemCopyReturn on a start) first, then the other copies; for a primary,
// its copies only, as no other version is ever tried here. See
// bloemSiblingsV3.
func (h *PlaybackHandler) bloemFallbackCandidates(ctx context.Context, requested *models.MediaFile, filter catalog.AccessFilter) []*models.MediaFile {
	siblings := h.bloemSiblingsV3(ctx, requested, filter)
	if bloemIsFallbackCopy(requested) {
		return append(bloemCopyReturn{}.primaries(requested, siblings), siblings.copies...)
	}
	return siblings.copies
}

// bloemSiblings are a file's siblings (bloemSiblingsV3).
type bloemSiblings struct {
	// primaries and copies are the present siblings the viewer may play,
	// those under a fallback root in copies, each a file of the same edition
	// first.
	primaries, copies []*models.MediaFile
	// editions are the editions (bloemEditionOf) of every primary of the
	// viewer's libraries, present or marked missing, whatever its quality:
	// the viewer's quality cap limits which primary may play, never which
	// editions the item has (catalog.HideFallbackVersionsFor clears it too).
	editions map[string]bool
}

// bloemSiblingsV3 lists file's siblings that the viewer may play (filter,
// the same per-file checks findAlternateFiles applies). It reads the catalog
// only and never touches the storage; with no fallback root it lists
// nothing.
//
// It cannot use findAlternateFiles: that hides the copies while a primary
// still reads as present and healthy, which it does until the failure that
// brought the caller here is recorded and read back. The edition and
// presentation-group match of findAlternateFiles is left out on purpose, as a
// copy may be filed under another edition or group (its group key comes from
// its release name); a copy gives way only to the primaries bloemCopyReturn
// allows. For a multipart item only the files
// of the same part are taken.
func (h *PlaybackHandler) bloemSiblingsV3(ctx context.Context, file *models.MediaFile, filter catalog.AccessFilter) bloemSiblings {
	var out bloemSiblings
	roots := fallbackroots.Default()
	versions := h.playbackVersionFiles()
	if roots == nil || file == nil || versions == nil {
		return out
	}
	var files []*models.MediaFile
	var err error
	if file.EpisodeID != "" {
		files, err = versions.GetByEpisodeID(ctx, file.EpisodeID)
	} else {
		files, err = versions.GetByContentID(ctx, file.ContentID)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not list the other files of a fallback file or its primary", logComponentKey, playbackLogValueV3, "file_id", file.ID, "error", err)
		return out
	}
	out.editions = make(map[string]bool)
	libraries := filter
	libraries.MaxPlaybackQuality = ""
	for _, f := range files {
		if f == nil || f.ID == file.ID || !catalog.FileAllowedByAccess(f, libraries) {
			continue
		}
		if file.PresentationPartTotal > 1 && f.PresentationPartTotal > 1 && f.PresentationPartIndex != file.PresentationPartIndex {
			continue
		}
		if file.PresentationPartTotal <= 1 && f.PresentationPartTotal > 1 && f.PresentationPartIndex > 1 {
			continue
		}
		fallback := roots.IsFallback(f.FilePath)
		if !fallback {
			out.editions[bloemEditionOf(f)] = true
		}
		switch {
		case !catalog.FileAllowedByAccess(f, filter):
		case f.MissingSince != nil:
		case fallback:
			out.copies = append(out.copies, f)
		default:
			out.primaries = append(out.primaries, f)
		}
	}
	sameEditionFirst := func(a, b *models.MediaFile) int {
		wantEdition := bloemEditionOf(file)
		return bloemBoolRank(bloemEditionOf(a) != wantEdition) - bloemBoolRank(bloemEditionOf(b) != wantEdition)
	}
	slices.SortStableFunc(out.primaries, sameEditionFirst)
	slices.SortStableFunc(out.copies, sameEditionFirst)
	return out
}

// bloemEditionOf is file's edition, its key's alias family when it has one
// (theatrical and theatrical_cut are one edition), else its key.
func bloemEditionOf(file *models.MediaFile) string {
	return cmp.Or(naming.EditionAliasFamily(file.EditionKey), file.EditionKey)
}

// bloemCopyReturn is what a request that names a fallback copy, or a replan
// of a session that plays it, knows about where it may go instead. A copy
// gives way only to a primary that may stand in for it (stands), so the
// viewer never lands on another edition, or on a part the position does not
// belong to. With none that plays, the copy plays.
type bloemCopyReturn struct {
	// first is the file the session asked for, on a replan; it is tried
	// first, whatever its edition.
	first *models.MediaFile
	// position is the session's position in the copy's clock, on a replan;
	// nil on a start.
	position *float64
	// sessionID is the session that replans, which a primary's failed read
	// counts against (bloemPrimaryReads); "" on a start.
	sessionID string
}

// stands reports whether primary may play in place of fallback, a copy:
//
//   - the file the session asked for (first), or a primary of the copy's
//     edition: the same edition (bloemEditionOf), or, for a copy that names
//     no edition, the item's only one (editions), as such a copy cannot say
//     which of several cuts it holds;
//   - of the copy's presentation structure (bloemSamePresentation): its kind,
//     episodes and parts. The name-derived presentation group is not
//     compared, as a copy is grabbed under another release name than its
//     primary;
//   - for a whole-file copy of a multipart item, part 1 only, which starts
//     where the copy does. A start begins there; a replan moves only while
//     its position lies inside part 1, where the two clocks agree, since
//     nothing here moves a position onto a later part's own clock.
func (b bloemCopyReturn) stands(fallback, primary *models.MediaFile, editions map[string]bool) bool {
	if primary.PresentationPartTotal > 1 && fallback.PresentationPartTotal <= 1 {
		if primary.PresentationPartIndex != 1 {
			return false
		}
		if b.position != nil && (primary.Duration <= 0 || *b.position >= float64(primary.Duration)) {
			return false
		}
	}
	if b.first != nil && primary.ID == b.first.ID {
		return true
	}
	if !bloemSamePresentation(fallback, primary) {
		return false
	}
	edition := bloemEditionOf(primary)
	if fallback.EditionKey == "" {
		return len(editions) == 1 && editions[edition]
	}
	return bloemEditionOf(fallback) == edition
}

// bloemSamePresentation reports whether a copy and a primary present the
// item alike: the same kind where both name one, the same episodes (a double
// episode never stands in for a single one, nor the reverse), and, where both
// are cut into parts, the same part of as many parts. A whole file beside a
// part is left to stands' part 1 rule.
func bloemSamePresentation(fallback, primary *models.MediaFile) bool {
	if fallback.PresentationKind != "" && primary.PresentationKind != "" && fallback.PresentationKind != primary.PresentationKind {
		return false
	}
	if bloemEpisodeRange(fallback) != bloemEpisodeRange(primary) {
		return false
	}
	if fallback.PresentationPartTotal > 1 && primary.PresentationPartTotal > 1 {
		return fallback.PresentationPartTotal == primary.PresentationPartTotal && fallback.PresentationPartIndex == primary.PresentationPartIndex
	}
	return true
}

// bloemEpisodeRange is the run of episodes a multi-episode file covers, the
// zero range for any other file.
func bloemEpisodeRange(file *models.MediaFile) [2]int {
	if file.MultiEpisodeEnd <= file.MultiEpisodeStart {
		return [2]int{}
	}
	return [2]int{file.MultiEpisodeStart, file.MultiEpisodeEnd}
}

// primaries lists the primaries that may stand in for fallback, first first.
func (b bloemCopyReturn) primaries(fallback *models.MediaFile, siblings bloemSiblings) []*models.MediaFile {
	candidates := siblings.primaries
	if b.first != nil && b.first.ID != fallback.ID && b.first.MissingSince == nil && !bloemIsFallbackCopy(b.first) {
		candidates = append([]*models.MediaFile{b.first}, slices.DeleteFunc(slices.Clone(candidates), func(f *models.MediaFile) bool { return f.ID == b.first.ID })...)
	}
	return slices.DeleteFunc(slices.Clone(candidates), func(f *models.MediaFile) bool { return !b.stands(fallback, f, siblings.editions) })
}

// bloemPreflightV3 is the preflight a start or replan runs on file, and
// returns the file to play. A fallback copy gives way to a primary that may
// stand in for it (back, bloemCopyReturn), that the viewer may play, that
// passes, and whose data reads (bloemPrimaryReads), so a request naming the
// copy reaches no fallback storage while that primary plays. Otherwise a file that passes plays itself, and a
// missing or unavailable one a copy that passes (for a copy, another copy).
// accept, when set, may turn down a file that passed, and the next is tried.
// When nothing plays, it returns file's error: Silo's, or unavailable when a
// missing file's stand-in may play once its storage is back.
func (h *PlaybackHandler) bloemPreflightV3(ctx context.Context, file *models.MediaFile, back bloemCopyReturn, filter catalog.AccessFilter, accept func(*models.MediaFile) bool) (*models.MediaFile, error) {
	var copies []*models.MediaFile
	listed := false
	var primaryErr error
	if bloemIsFallbackCopy(file) {
		siblings := h.bloemSiblingsV3(ctx, file, filter)
		copies, listed = siblings.copies, true
		// The read runs before accept, which moves a replan's tracks onto the
		// file it takes.
		reads := func(primary *models.MediaFile) bool {
			return bloemPrimaryReads(ctx, back.sessionID, primary, back.position) && (accept == nil || accept(primary))
		}
		var primary *models.MediaFile
		if primary, primaryErr = h.bloemFirstPlayableV3(ctx, back.primaries(file, siblings), filter, reads); primary != nil {
			slog.InfoContext(ctx, "playing the primary of a requested fallback copy", logComponentKey, playbackLogValueV3,
				"file_id", file.ID, "primary_file_id", primary.ID)
			return primary, nil
		}
	}
	err := preflightPlaybackFile(ctx, file, h.MissingMarker, h.EventsHub)
	if err == nil {
		if accept == nil || accept(file) {
			return file, nil
		}
		return nil, errors.New("playback preflight candidate rejected")
	}
	if !bloemFallbackApplies(err) {
		return nil, err
	}
	if !listed {
		copies = h.bloemSiblingsV3(ctx, file, filter).copies
	}
	fallback, candidateErr := h.bloemFirstPlayableV3(ctx, copies, filter, accept)
	if fallback == nil {
		return nil, bloemUnplayableError(err, bloemCandidateError(primaryErr, candidateErr))
	}
	slog.InfoContext(ctx, "playing the fallback copy of an unplayable file", logComponentKey, playbackLogValueV3,
		"file_id", file.ID, "fallback_file_id", fallback.ID, "missing", isPlaybackFileMissing(err))
	return fallback, nil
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
	return h.bloemRecoverMissingStartFileV3(r, fileID, file, err)
}

// bloemRecoverMissingStartFileV3 recovers a missing start file loaded by
// Wave 1 when a playable fallback copy exists for the viewer.
func (h *PlaybackHandler) bloemRecoverMissingStartFileV3(r *http.Request, fileID int, file *models.MediaFile, err error) (*models.MediaFile, error) {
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

// bloemStartFallbackV3 is the file a start plays in place of from: a copy in
// place of a primary that cannot play, or a primary in place of a copy.
type bloemStartFallbackV3 struct {
	from, file *models.MediaFile
}

// bloemSkipStartProbeV3 reports whether a start should skip probing file before
// preflight because the file is already known missing or its storage is in
// trouble; probing hung storage would stall the start before fallback applies.
func bloemSkipStartProbeV3(file *models.MediaFile) bool {
	return file != nil && (file.MissingSince != nil || storagetrouble.InTrouble(file.ID, file.FilePath))
}

// bloemStartPreflightV3 is the start's preflight of file (bloemPreflightV3).
// When file itself plays it returns nil; when another file plays in its
// place, that file, which apply switches the start to. Otherwise it returns
// the start's error: Silo's, or the 503 for an unavailable source.
func (h *PlaybackHandler) bloemStartPreflightV3(r *http.Request, file *models.MediaFile) (*bloemStartFallbackV3, error) {
	played, err := h.bloemPreflightV3(r.Context(), file, bloemCopyReturn{}, requestAccessFilter(r), nil)
	if err != nil {
		return nil, bloemPreflightOperationError(err)
	}
	if played.ID == file.ID {
		return nil, nil
	}
	return &bloemStartFallbackV3{from: file, file: played}, nil
}

type bloemSkipPreflightKey struct{}

func withBloemSkipPreflightFile(ctx context.Context, fileID int) context.Context {
	return context.WithValue(ctx, bloemSkipPreflightKey{}, fileID)
}

func bloemPreflightSkipped(ctx context.Context, file *models.MediaFile) bool {
	if file == nil {
		return false
	}
	skippedID, ok := ctx.Value(bloemSkipPreflightKey{}).(int)
	return ok && skippedID == file.ID
}

type bloemStartPreflightPrepV3 struct {
	fallback   *bloemStartFallbackV3
	copies     []*models.MediaFile
	listed     bool
	primaryErr error
}

// bloemPrepareStartPreflightV3 runs before Wave 2's preflightPlaybackFile so
// a request naming a fallback copy returns to a healthy primary without ever
// statting the fallback copy's storage.
func (h *PlaybackHandler) bloemPrepareStartPreflightV3(r *http.Request, file *models.MediaFile) (*http.Request, bloemStartPreflightPrepV3) {
	if !bloemIsFallbackCopy(file) {
		return r, bloemStartPreflightPrepV3{}
	}
	ctx := r.Context()
	filter := requestAccessFilter(r)
	siblings := h.bloemSiblingsV3(ctx, file, filter)
	reads := func(primary *models.MediaFile) bool {
		return bloemPrimaryReads(ctx, "", primary, nil)
	}
	primary, primaryErr := h.bloemFirstPlayableV3(ctx, bloemCopyReturn{}.primaries(file, siblings), filter, reads)
	prep := bloemStartPreflightPrepV3{
		copies:     siblings.copies,
		listed:     true,
		primaryErr: primaryErr,
	}
	if primary != nil {
		slog.InfoContext(ctx, "playing the primary of a requested fallback copy", logComponentKey, playbackLogValueV3,
			"file_id", file.ID, "primary_file_id", primary.ID)
		prep.fallback = &bloemStartFallbackV3{from: file, file: primary}
		return r.WithContext(withBloemSkipPreflightFile(ctx, file.ID)), prep
	}
	return r, prep
}

// bloemResolveStartPreflightV3 reconciles Wave 2's preflight result with
// Bloem's fallback-copy return, fallback-copy selection, and 503 unavailable
// storage error without repeating a passing primary's preflight.
func (h *PlaybackHandler) bloemResolveStartPreflightV3(r *http.Request, file *models.MediaFile, prep bloemStartPreflightPrepV3, preflightErr error) (*bloemStartFallbackV3, error, bool) {
	if prep.fallback != nil {
		return prep.fallback, nil, true
	}
	if preflightErr == nil {
		return nil, nil, false
	}
	if !bloemFallbackApplies(preflightErr) {
		return nil, bloemPreflightOperationError(preflightErr), true
	}
	ctx := r.Context()
	filter := requestAccessFilter(r)
	copies := prep.copies
	if !prep.listed {
		copies = h.bloemSiblingsV3(ctx, file, filter).copies
	}
	fallback, candidateErr := h.bloemFirstPlayableV3(ctx, copies, filter, nil)
	if fallback == nil {
		return nil, bloemPreflightOperationError(bloemUnplayableError(preflightErr, bloemCandidateError(prep.primaryErr, candidateErr))), true
	}
	slog.InfoContext(ctx, "playing the fallback copy of an unplayable file", logComponentKey, playbackLogValueV3,
		"file_id", file.ID, "fallback_file_id", fallback.ID, "missing", isPlaybackFileMissing(preflightErr))
	return &bloemStartFallbackV3{from: file, file: fallback}, nil, true
}

// bloemResumePartPreflightV3 keeps multipart resume on the fallback-aware
// preflight path: when resume stays on requestedFile, Wave 2 already checked it
// (and resolved any fallback); when resume switches to another part, that part
// runs through bloemStartPreflightV3.
func (h *PlaybackHandler) bloemResumePartPreflightV3(r *http.Request, requestedFile, target *models.MediaFile, audioIndex int) (*models.MediaFile, int, bool, error) {
	if target.ID == requestedFile.ID {
		return requestedFile, audioIndex, true, nil
	}
	effectiveFile := h.ensurePlaybackProbe(r.Context(), target)
	audioIndex = remapAudioIndexV3(requestedFile, effectiveFile, audioIndex)
	partFallback, preflightErr := h.bloemStartPreflightV3(r, effectiveFile)
	if preflightErr != nil {
		return effectiveFile, audioIndex, true, preflightErr
	}
	if partFallback != nil {
		audioIndex = remapAudioIndexV3(effectiveFile, partFallback.file, audioIndex)
		effectiveFile = partFallback.file
	}
	return effectiveFile, audioIndex, true, nil
}

// apply switches the start from effectiveFile to the file that stands in
// for it, and moves the audio track and the request's subtitle onto that
// file: the audio from effectiveFile, the subtitle, which the request names
// on requestedFile, from there. A subtitle the file lacks is dropped with a
// warning; subtitles never refuse the start. A nil fallback, or one for
// another file, leaves everything as it is.
func (f *bloemStartFallbackV3) apply(ctx context.Context, h *PlaybackHandler, requestedFile, effectiveFile *models.MediaFile, audioIndex int, req *playback.StartRequestV3, warnings *[]playback.DegradationWarningV3) (*models.MediaFile, int) {
	if f == nil || effectiveFile == nil || effectiveFile.ID != f.from.ID {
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

// bloemReplanPreflightV3 is the replan's preflight of the effective file
// (bloemPreflightV3). A fallback copy gives way to a primary that may stand
// in for it (bloemCopyReturn: the requested one first, else one of the
// copy's edition) and whose data reads, so a session that plays the copy
// returns to its primary on its next replan once that reads again. A file that passes is
// otherwise returned as it is, and a missing or unavailable one moves to a
// copy that passes. Any move takes the tracks as an intent change moves them;
// a file the audio cannot move to is passed over. A seek-scoped replan moves
// too: Silo keeps a seek on the version it plays, and the copy and its
// primary are the same content, so the seek position stays valid; a seek
// reanchor that moved then plans afresh (the hook in executeReplanV3), as its
// frozen recipe names the file it left. No other version is ever tried here.
// When nothing plays, an unavailable source is a dependency that is down,
// which decides no replan and is retried; anything else is Silo's terminal.
func (h *PlaybackHandler) bloemReplanPreflightV3(r *http.Request, file *models.MediaFile, in bloemReplanSourceV3) (*models.MediaFile, *transportErrorV3) {
	ctx := r.Context()
	back := bloemCopyReturn{position: in.start.StartPosition, sessionID: chi.URLParam(r, "session_id")}
	if in.requestedResolved {
		back.first = in.requested
	}
	played, err := h.bloemPreflightV3(ctx, file, back, requestAccessFilter(r), func(to *models.MediaFile) bool {
		return to.ID == file.ID || h.bloemMoveReplanTracksV3(ctx, file, to, in)
	})
	if err == nil {
		return played, nil
	}
	if !isPlaybackFileMissing(err) && isPlaybackFileUnavailable(err) {
		return file, &transportErrorV3{reason: playbackSourceUnavailableCode, message: playbackSourceUnavailableMessage, retryable: true, dependencyUnavailable: true, cause: err}
	}
	return file, &transportErrorV3{reason: "source_unavailable", message: "The effective media source is unavailable.", cause: err}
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
		if errors.Is(err, errSubtitleStoreUnavailableV3) {
			// Do not silently wipe active subtitles on a transient subtitle-store failure.
			return false
		}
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

// bloemReturnReadWait bounds how long a request waits on the read that
// checks a primary before it leaves a copy for it; a variable for tests.
var bloemReturnReadWait = playbackPreflightStatTimeout
