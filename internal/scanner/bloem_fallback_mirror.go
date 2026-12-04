package scanner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// probeSourceMirror is the media_files.probe_source of a mirrored fallback
// copy whose media info was taken from its primary instead of a probe.
const probeSourceMirror = "mirror"

// A fallback root with a mirrors_prefix holds copies at the same relative
// paths as their primaries (fallbackroots.MirrorOf). Probing such a copy, and
// hashing it, reads it from storage where every read costs, and a normal
// match finds it only by its folder or name. So the scan catalogs a new copy
// whose primary is a cataloged, fully probed file of the same library from
// the primary's row instead: the copy joins the primary's item and episodes
// with the primary's season, episode, multi-episode range, edition and parts,
// so the hiding and hand-back rules pair them as they pair a normally matched
// copy, and takes the primary's media info (streams, duration, chapters,
// container), marked probe_source "mirror". Its size and modification time
// are its own (the stat of its link target), and its bit rate follows its own
// size. Nothing reads the copy: no probe, no OSHash. Any other file, and a
// copy whose primary is missing, elsewhere or not fully probed, is scanned as
// Silo scans it. Without a root with a mirrors_prefix every call returns at
// the first check.

// bloemScanMirroredCopy catalogs a new file (processFile's branch for a path
// with no row) that is a mirrored fallback copy of a cataloged primary, as
// above, and reports whether it did. A database error reading the primary is
// returned with true, so the file is retried by a later scan rather than
// probed now.
func (s *Scanner) bloemScanMirroredCopy(
	ctx context.Context,
	folder *models.MediaFolder,
	filePath string,
	fileSize int64,
	fileModifiedAt time.Time,
	assignment fileRootAssignment,
	groupAssignment fileGroupAssignment,
	externalSubs func() []ExternalSubtitleInfo,
) (bool, error) {
	primaryPath, ok := fallbackroots.MirrorOf(filePath)
	if !ok || folder == nil {
		return false, nil
	}
	primary, err := s.fileRepo.GetByPath(ctx, primaryPath)
	if errors.Is(err, ErrFileNotFound) {
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("reading primary %s of mirrored copy %s: %w", primaryPath, filePath, err)
	}
	if primary.MediaFolderID != folder.ID || primary.ExtraID != "" || NeedsCriticalProbeRepair(primary) {
		return false, nil
	}

	mf := models.MediaFile{
		MediaFolderID:  folder.ID,
		FilePath:       filePath,
		FileSize:       fileSize,
		FileModifiedAt: &fileModifiedAt,
	}
	populateScanIdentity(&mf, filePath, folder.Type, assignment, groupAssignment, nil)
	joinMirroredPrimary(&mf, primary)
	copyMirroredMediaInfo(&mf, primary)
	if needsCriticalProbeRepairScanState(scanStateFromMediaFile(&mf)) {
		// The next scan would probe the copy to repair the row.
		return false, nil
	}
	mf.ExternalSubtitles = externalSubtitleModels(externalSubs())

	upserted, err := s.fileRepo.Upsert(ctx, mf)
	if err != nil {
		return true, fmt.Errorf("upserting mirrored copy %s: %w", filePath, err)
	}
	if err := s.enqueueMetadataWork(ctx, folder, upserted); err != nil {
		return true, fmt.Errorf("enqueueing metadata work for mirrored copy %s: %w", filePath, err)
	}
	slog.DebugContext(ctx, "scanner: mirrored fallback copy joined its primary without a probe", "component", "scanner",
		"path", filePath, "primary", primaryPath, "primary_file_id", primary.ID)
	return true, nil
}

// joinMirroredPrimary gives the copy the primary's item and episodes, and the
// fields that pair it with the primary: season and episode, the multi-episode
// range, the edition and the parts. Its root and group identity stay its own
// (populateScanIdentity), as a normally matched copy's do.
func joinMirroredPrimary(mf, primary *models.MediaFile) {
	mf.ContentID = primary.ContentID
	mf.EpisodeID = primary.EpisodeID
	mf.SeasonNumber = primary.SeasonNumber
	mf.EpisodeNumber = primary.EpisodeNumber
	mf.MultiEpisodeStart = primary.MultiEpisodeStart
	mf.MultiEpisodeEnd = primary.MultiEpisodeEnd
	mf.EditionRaw = primary.EditionRaw
	mf.EditionKey = primary.EditionKey
	mf.EditionConfidence = nil
	if primary.EditionConfidence != nil {
		confidence := *primary.EditionConfidence
		mf.EditionConfidence = &confidence
	}
	mf.EditionSource = primary.EditionSource
	mf.PresentationKind = primary.PresentationKind
	mf.PresentationGroupKey = primary.PresentationGroupKey
	mf.PresentationPartIndex = primary.PresentationPartIndex
	mf.PresentationPartTotal = primary.PresentationPartTotal
}

// copyMirroredMediaInfo gives the copy the primary's probe results, as
// applyProbeData would from a probe of the copy. The bit rate follows the
// copy's own size when it differs from the primary's.
func copyMirroredMediaInfo(mf, primary *models.MediaFile) {
	mf.CodecVideo = primary.CodecVideo
	mf.CodecAudio = primary.CodecAudio
	mf.Resolution = primary.Resolution
	mf.AudioChannels = primary.AudioChannels
	mf.HDR = primary.HDR
	mf.Container = primary.Container
	mf.Duration = primary.Duration
	mf.PreciseDuration = primary.PreciseDuration
	mf.AudioDetails = primary.AudioDetails
	mf.Bitrate = mirroredBitrate(mf.FileSize, primary)
	mf.VideoTracks = slices.Clone(primary.VideoTracks)
	mf.AudioTracks = slices.Clone(primary.AudioTracks)
	mf.SubtitleTracks = slices.Clone(primary.SubtitleTracks)
	if mf.SubtitleTracks == nil {
		mf.SubtitleTracks = []models.SubtitleTrack{}
	}
	mf.Chapters = slices.Clone(primary.Chapters)
	if primary.Chapters != nil && mf.Chapters == nil {
		mf.Chapters = []models.MediaChapter{}
	}
	mf.ProbeSource = probeSourceMirror
	now := time.Now().UTC()
	mf.ProbeUpdatedAt = &now
	mf.ProbeFailedAt = nil
}

// mirroredBitrate is the primary's bit rate (kbps) for a copy of the same
// size, and otherwise the copy's size over the primary's duration.
func mirroredBitrate(size int64, primary *models.MediaFile) int {
	seconds := primary.PreciseDuration
	if seconds <= 0 {
		seconds = float64(primary.Duration)
	}
	if size == primary.FileSize || primary.Bitrate <= 0 || seconds <= 0 || size <= 0 {
		return primary.Bitrate
	}
	return int(float64(size) * 8 / 1000 / seconds)
}
