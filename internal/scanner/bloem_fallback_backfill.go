package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// skippedFallbackFileInfo is returned by statFile when a backfill skips a
// fallback or native file: Size() == -1 never equals the row's stored size, so
// HDR10PlusBackfiller treats it as changed without reading disk or writing DB.
type skippedFallbackFileInfo struct{}

func (skippedFallbackFileInfo) Name() string       { return "" }
func (skippedFallbackFileInfo) Size() int64        { return -1 }
func (skippedFallbackFileInfo) Mode() fs.FileMode  { return 0 }
func (skippedFallbackFileInfo) ModTime() time.Time { return time.Time{} }
func (skippedFallbackFileInfo) IsDir() bool        { return false }
func (skippedFallbackFileInfo) Sys() any           { return nil }

// NewBloemHDR10PlusBackfiller is Silo's HDR10+ backfiller with fallback copies
// and native storage files skipped unread: decoding a frame on fallback storage
// costs a remote read for a copy that mirrors its primary.
func NewBloemHDR10PlusBackfiller(repo *FileRepository, ffprobePath string) *HDR10PlusBackfiller {
	b := NewHDR10PlusBackfiller(repo, ffprobePath)
	if b == nil {
		return nil
	}
	readFrame := b.readFrame
	statFile := b.statFile
	b.readFrame = func(ctx context.Context, ffprobePath, filePath, streamSpecifier string) (firstVideoFrame, error) {
		if storagesource.IsNativeLocation(filePath) || fallbackroots.SkipsBackgroundReads(filePath) {
			return firstVideoFrame{}, nil
		}
		return readFrame(ctx, ffprobePath, filePath, streamSpecifier)
	}
	b.statFile = func(path string) (fs.FileInfo, error) {
		if storagesource.IsNativeLocation(path) || fallbackroots.SkipsBackgroundReads(path) {
			return skippedFallbackFileInfo{}, nil
		}
		return statFile(path)
	}
	return b
}

// BloemMatroskaTrackBackfiller wraps MatroskaTrackBackfiller so fallback copies
// (fallbackroots.SkipsBackgroundReadsSQL) and native storage locations are
// excluded before any Matroska EBML read touches metered fallback storage.
type BloemMatroskaTrackBackfiller struct {
	inner *MatroskaTrackBackfiller
}

// NewBloemMatroskaTrackBackfiller returns a Matroska track backfiller that
// skips fallback copies and native storage files unread.
func NewBloemMatroskaTrackBackfiller(repo *FileRepository) *BloemMatroskaTrackBackfiller {
	inner := NewMatroskaTrackBackfiller(repo)
	if inner == nil {
		return nil
	}
	return &BloemMatroskaTrackBackfiller{inner: inner}
}

func (b *BloemMatroskaTrackBackfiller) Run(ctx context.Context, progress func(MatroskaTrackBackfillResult, float64)) (MatroskaTrackBackfillResult, error) {
	var result MatroskaTrackBackfillResult
	if b == nil || b.inner == nil || b.inner.pool == nil {
		return result, nil
	}
	var maxID int
	if err := b.inner.pool.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM media_files`).Scan(&maxID); err != nil {
		return result, fmt.Errorf("reading media_files id range: %w", err)
	}
	afterID := 0
	consecutiveTimeouts := 0
	for {
		candidates, lastID, rowCount, err := b.loadCandidates(ctx, afterID)
		if err != nil {
			return result, err
		}
		if rowCount == 0 {
			return result, nil
		}
		afterID = lastID

		var mu sync.Mutex
		group, groupCtx := errgroup.WithContext(ctx)
		group.SetLimit(b.inner.workers)
		for _, candidate := range candidates {
			if storagesource.IsNativeLocation(candidate.path) || fallbackroots.SkipsBackgroundReads(candidate.path) {
				continue
			}
			c := candidate
			group.Go(func() error {
				outcome, err := b.inner.backfillFile(groupCtx, c)
				if err != nil {
					return err
				}
				mu.Lock()
				defer mu.Unlock()
				result.Checked++
				switch outcome {
				case matroskaTrackOutcomeUpdated:
					result.Updated++
					consecutiveTimeouts = 0
				case matroskaTrackOutcomeUnmatched:
					result.Unmatched++
					consecutiveTimeouts = 0
				case matroskaTrackOutcomeChanged:
					result.Changed++
					consecutiveTimeouts = 0
				case matroskaTrackOutcomeFailed:
					result.Failed++
					consecutiveTimeouts = 0
				case matroskaTrackOutcomeTimedOut:
					result.TimedOut++
					consecutiveTimeouts++
					if consecutiveTimeouts >= matroskaTrackBackfillMaxTimeouts {
						return errMatroskaTrackStorageStalled
					}
				}
				return nil
			})
		}
		if err := group.Wait(); err != nil {
			return result, err
		}
		if progress != nil && maxID > 0 {
			pct := float64(afterID) * 100 / float64(maxID)
			if pct > 100 {
				pct = 100
			}
			progress(result, pct)
		}
	}
}

func (b *BloemMatroskaTrackBackfiller) loadCandidates(ctx context.Context, afterID int) (candidates []matroskaTrackCandidate, lastID, rowCount int, err error) {
	args := []any{afterID, b.inner.batch, matroskaBackfillTrackCodecs, matroskaTrackMatcherVersion}
	fallbackFilter := ""
	if cond, vals := fallbackroots.SkipsBackgroundReadsSQL("mf.file_path", len(args)+1); cond != "" {
		fallbackFilter = "\n\t\t  AND NOT " + cond
		args = append(args, vals...)
	}
	rows, err := b.inner.pool.Query(ctx, `
		SELECT mf.id, mf.file_path, mf.file_size, mf.file_modified_at, mf.video_tracks, mf.audio_tracks, mf.subtitle_tracks,
		       `+matroskaTrackProbeMD5+`
		FROM media_files mf
		WHERE mf.id > $1
		  AND mf.container = 'mkv'
		  AND mf.missing_since IS NULL
		  AND mf.file_size IS NOT NULL
		  AND jsonb_typeof(mf.subtitle_tracks) = 'array'
		  AND EXISTS (
			SELECT 1 FROM jsonb_array_elements(mf.subtitle_tracks) t
			WHERE COALESCE(t->>'container_track_id', '') = ''
			  AND lower(COALESCE(t->>'codec', '')) = ANY($3::text[])
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM matroska_track_backfill_checks c
			WHERE c.media_file_id = mf.id
			  AND c.matcher_version = $4
			  AND c.file_size = mf.file_size
			  AND c.file_modified_at IS NOT DISTINCT FROM mf.file_modified_at
			  AND c.probe_md5 = `+matroskaTrackProbeMD5+`
		  )`+fallbackFilter+`
		ORDER BY mf.id
		LIMIT $2`, args...)
	if err != nil {
		return nil, afterID, 0, fmt.Errorf("loading matroska track backfill candidates: %w", err)
	}
	defer rows.Close()
	lastID = afterID
	for rows.Next() {
		var (
			c                    matroskaTrackCandidate
			videoJSON, audioJSON []byte
			videoTracks          []json.RawMessage
			audioTracks          []json.RawMessage
		)
		if err := rows.Scan(&c.id, &c.path, &c.size, &c.modifiedAt, &videoJSON, &audioJSON, &c.subtitleJSON, &c.probeMD5); err != nil {
			return nil, afterID, 0, fmt.Errorf("scanning matroska track backfill candidate: %w", err)
		}
		lastID = c.id
		rowCount++
		_ = json.Unmarshal(videoJSON, &videoTracks)
		_ = json.Unmarshal(audioJSON, &audioTracks)
		if err := json.Unmarshal(c.subtitleJSON, &c.subtitleTracks); err != nil {
			slog.WarnContext(ctx, "scanner: skipping file with unreadable subtitle_tracks",
				"component", "scanner", "file_id", c.id, "error", err)
			continue
		}
		c.videoTracks, c.audioTracks = len(videoTracks), len(audioTracks)
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, afterID, 0, fmt.Errorf("iterating matroska track backfill candidates: %w", err)
	}
	return candidates, lastID, rowCount, nil
}
