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
	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/storagesource"

	"google.golang.org/protobuf/proto"
)

// probeSourceMirror is the media_files.probe_source of a mirrored fallback
// copy whose media info was taken from its primary instead of a probe.
const probeSourceMirror = "mirror"

// A fallback root with a mirrors_prefix holds copies at the same relative
// paths as their primaries (fallbackroots.MirrorOf), and only exact releases
// of them: byte for byte the primary's file. Probing such a copy, and hashing
// it, reads it from storage where every read costs, and a normal match finds
// it only by its folder or name. So the scan catalogs a copy whose primary is
// a cataloged, fully probed file of the same library, of the same size within
// mirrorSizeTolerance, from the primary's row instead: the copy joins the
// primary's item and episodes with the primary's season, episode,
// multi-episode range, edition and parts, so the hiding and hand-back rules
// pair them as they pair a normally matched copy, and takes the primary's
// media info (streams, duration, chapters, container), marked probe_source
// "mirror". Its size and modification time are its own (the stat of its link
// target), and its bit rate follows its own size. Nothing reads the copy: no
// probe, no OSHash. That holds for a new copy and for one whose row is marked
// missing and comes back (a copy loaded again after a rollback). Any other
// file, and a copy whose primary is gone, elsewhere, not fully probed or of
// another size (a different release misplaced under the root), is scanned as
// Silo scans it. Without a root with a mirrors_prefix every call returns at
// the first check.

// mirrorSizeTolerance is how far, as a fraction of the primary's size, a
// copy's size may be from it and still count as the primary's release. An
// exact release has the primary's size; a substitute is probed instead of
// taking media info that describes another file.
const mirrorSizeTolerance = 0.01

// bloemScanMirroredCopy catalogs a new file (processFile's branch for a path
// with no row) that is a mirrored fallback copy of a cataloged primary, as
// above, and reports whether it did. A database error is returned with true,
// so the file is retried by a later scan rather than probed now.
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
	return s.catalogMirroredCopy(ctx, folder, filePath, nil, fileSize, fileModifiedAt, assignment, groupAssignment,
		func() ([]models.ExternalSubtitle, error) { return externalSubtitleModels(externalSubs()), nil })
}

// bloemRescanMirroredCopy is bloemScanMirroredCopy for a file whose row is
// marked missing and has come back (processFile's branch for a path with a
// row, after a retitle's stand-in had its chance to take the path back). The
// row keeps its id. A present row is left to Silo's update path.
func (s *Scanner) bloemRescanMirroredCopy(
	ctx context.Context,
	folder *models.MediaFolder,
	filePath string,
	existing *scanStateFile,
	fileSize int64,
	fileModifiedAt time.Time,
	assignment fileRootAssignment,
	groupAssignment fileGroupAssignment,
	externalSubs func() ([]models.ExternalSubtitle, error),
) (bool, error) {
	if existing == nil || existing.MissingSince == nil {
		return false, nil
	}
	return s.catalogMirroredCopy(ctx, folder, filePath, existing, fileSize, fileModifiedAt, assignment, groupAssignment, externalSubs)
}

// bloemRescanPresentMirroredCopy re-mirrors an already-present mirrored copy
// when an update reason fired (size/mtime upgrade, sidecar subtitles, or
// identity/grouping reassignment), avoiding OSHash and ffprobe reads on
// fallback storage.
func (s *Scanner) bloemRescanPresentMirroredCopy(
	ctx context.Context,
	folder *models.MediaFolder,
	filePath string,
	existing *scanStateFile,
	fileSize int64,
	fileModifiedAt time.Time,
	assignment fileRootAssignment,
	groupAssignment fileGroupAssignment,
	externalSubs func() ([]models.ExternalSubtitle, error),
) (bool, error) {
	if existing == nil || existing.MissingSince != nil {
		return false, nil
	}
	return s.catalogMirroredCopy(ctx, folder, filePath, existing, fileSize, fileModifiedAt, assignment, groupAssignment, externalSubs)
}

// bloemIdentityOnlyFastPathAllowed permits the metadata-only identity update
// fast path for mirrored fallback copies, which deliberately skip OSHash
// (leaving FileHash empty).
func bloemIdentityOnlyFastPathAllowed(existing *scanStateFile) bool {
	return existing != nil && existing.ProbeSource == probeSourceMirror
}

func (s *Scanner) catalogMirroredCopy(
	ctx context.Context,
	folder *models.MediaFolder,
	filePath string,
	existing *scanStateFile,
	fileSize int64,
	fileModifiedAt time.Time,
	assignment fileRootAssignment,
	groupAssignment fileGroupAssignment,
	externalSubs func() ([]models.ExternalSubtitle, error),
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
	if primary.MediaFolderID != folder.ID || primary.ExtraID != "" || primary.ContentID == "" || NeedsCriticalProbeRepair(primary) {
		return false, nil
	}
	if !sameMirroredSize(fileSize, primary.FileSize) {
		slog.InfoContext(ctx, "scanner: fallback copy under a mirroring root differs in size from its primary; probing it", "component", "scanner",
			"path", filePath, "size", fileSize, "primary", primaryPath, "primary_size", primary.FileSize)
		return false, nil
	}

	mf := models.MediaFile{
		MediaFolderID:  folder.ID,
		FilePath:       filePath,
		FileSize:       fileSize,
		FileModifiedAt: &fileModifiedAt,
	}
	populateScanIdentity(&mf, filePath, folder.Type, assignment, groupAssignment, existing)
	joinMirroredPrimary(&mf, primary)
	copyMirroredMediaInfo(&mf, primary)
	if needsCriticalProbeRepairScanState(scanStateFromMediaFile(&mf)) {
		// The next scan would probe the copy to repair the row.
		return false, nil
	}
	mf.ExternalSubtitles, err = externalSubs()
	if err != nil {
		return true, err
	}

	upserted, err := s.fileRepo.Upsert(ctx, mf)
	if err != nil {
		return true, fmt.Errorf("upserting mirrored copy %s: %w", filePath, err)
	}
	// The copy already joined its matched primary's ContentID (and EpisodeID
	// for TV); enqueue metadata work only if matching is still incomplete, so
	// mirrored TV scans never stall on series_root_match_queue drain.
	if upserted.ContentID == "" || (folder.Type == "series" && upserted.EpisodeID == "") {
		if err := s.enqueueMetadataWork(ctx, folder, upserted); err != nil {
			return true, fmt.Errorf("enqueueing metadata work for mirrored copy %s: %w", filePath, err)
		}
	}
	slog.DebugContext(ctx, "scanner: mirrored fallback copy joined its primary without a probe", "component", "scanner",
		"path", filePath, "primary", primaryPath, "primary_file_id", primary.ID, "returned", existing != nil)
	return true, nil
}

// sameMirroredSize reports whether a copy of size bytes can be the release
// of a primary of primarySize bytes (mirrorSizeTolerance).
func sameMirroredSize(size, primarySize int64) bool {
	if size <= 0 || primarySize <= 0 {
		return false
	}
	diff := size - primarySize
	if diff < 0 {
		diff = -diff
	}
	return float64(diff) <= mirrorSizeTolerance*float64(primarySize)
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
	mf.Chapters = cloneMirroredChapters(primary.Chapters)
	mf.ProbeSource = probeSourceMirror
	now := time.Now().UTC()
	mf.ProbeUpdatedAt = &now
	mf.ProbeFailedAt = nil
}

// cloneMirroredChapters copies only pure chapter timing/title metadata from the
// primary, stripping per-file chapter thumbnail S3 paths, thumbhashes, and
// failure/retry state so a mirrored copy can never alias or trigger GC of the
// primary's stored thumbnails.
func cloneMirroredChapters(src []models.MediaChapter) []models.MediaChapter {
	if src == nil {
		return nil
	}
	out := make([]models.MediaChapter, len(src))
	for i, ch := range src {
		out[i] = models.MediaChapter{
			Index:        ch.Index,
			Title:        ch.Title,
			StartSeconds: ch.StartSeconds,
			EndSeconds:   ch.EndSeconds,
			Source:       ch.Source,
		}
	}
	return out
}

// mirroredBitrate is the primary's bit rate (kbps), scaled to the copy's
// size when that differs from the primary's.
func mirroredBitrate(size int64, primary *models.MediaFile) int {
	if size == primary.FileSize || primary.Bitrate <= 0 || primary.FileSize <= 0 || size <= 0 {
		return primary.Bitrate
	}
	return int(float64(primary.Bitrate) * float64(size) / float64(primary.FileSize))
}

// MirrorStorageVideo checks whether a native storage fallback entry mirrors an
// already-cataloged, fully probed primary file of the same library (via
// fallbackroots.MirrorOfLogicalPath). When it does, it returns a StorageMovie
// carrying that primary so publication joins the primary's item/episode and
// copies its media info without reading a single byte from the remote provider.
func (s *Scanner) MirrorStorageVideo(ctx context.Context, folder *models.MediaFolder, location storagesource.Location, entry *storagev1.Entry) (StorageMovie, bool, error) {
	if s == nil || s.fileRepo == nil || folder == nil || entry == nil || !location.FallbackScoped {
		return StorageMovie{}, false, nil
	}
	primaryPath, ok := fallbackroots.MirrorOfLogicalPath(storagesource.LocationCatalogPrefix(location.ID), entry.GetLogicalPath())
	if !ok {
		return StorageMovie{}, false, nil
	}
	primary, err := s.fileRepo.GetByPath(ctx, primaryPath)
	if errors.Is(err, ErrFileNotFound) {
		return StorageMovie{}, false, nil
	}
	if err != nil {
		return StorageMovie{}, true, fmt.Errorf("reading primary %s of mirrored storage copy %s: %w", primaryPath, entry.GetLogicalPath(), err)
	}
	if primary.MediaFolderID != folder.ID || primary.ExtraID != "" || primary.ContentID == "" || NeedsCriticalProbeRepair(primary) {
		return StorageMovie{}, false, nil
	}
	if !sameMirroredSize(entry.GetSize(), primary.FileSize) {
		slog.InfoContext(ctx, "scanner: native fallback copy under a mirroring root differs in size from its primary; probing it", "component", "scanner",
			"logical_path", entry.GetLogicalPath(), "size", entry.GetSize(), "primary", primaryPath, "primary_size", primary.FileSize)
		return StorageMovie{}, false, nil
	}
	return StorageMovie{Entry: proto.CloneOf(entry), MirrorPrimary: primary}, true, nil
}
