package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// BloemHDR10PlusBackfiller wraps Silo's HDR10PlusBackfiller so fallback copies
// (fallbackroots.SkipsBackgroundReadsSQL) and native storage locations are
// excluded in SQL before any frame decode or stat touches metered fallback
// storage, without inflating Changed counts.
type BloemHDR10PlusBackfiller struct {
	inner *HDR10PlusBackfiller
}

// NewBloemHDR10PlusBackfiller returns an HDR10+ backfiller that skips fallback
// copies and native storage files unread.
func NewBloemHDR10PlusBackfiller(repo *FileRepository, ffprobePath string) *BloemHDR10PlusBackfiller {
	inner := NewHDR10PlusBackfiller(repo, ffprobePath)
	if inner == nil {
		return nil
	}
	return &BloemHDR10PlusBackfiller{inner: inner}
}

func (b *BloemHDR10PlusBackfiller) Run(ctx context.Context, progress func(HDR10PlusBackfillResult, float64)) (HDR10PlusBackfillResult, error) {
	var result HDR10PlusBackfillResult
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
			logHDR10PlusUnreadable(ctx, result)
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
				if outcome == hdr10PlusOutcomeTimedOut {
					consecutiveTimeouts++
				} else {
					consecutiveTimeouts = 0
				}
				switch outcome {
				case hdr10PlusOutcomeHDR10Plus:
					result.HDR10Plus++
				case hdr10PlusOutcomeFrameRangeOnly:
					result.FrameRangeOnly++
				case hdr10PlusOutcomeNotHDR10Plus:
					result.NotHDR10Plus++
				case hdr10PlusOutcomeChanged:
					result.Changed++
				case hdr10PlusOutcomeUnreadable:
					result.Unreadable++
				case hdr10PlusOutcomeTimedOut:
					result.TimedOut++
				}
				if consecutiveTimeouts >= hdr10PlusBackfillMaxTimeouts {
					return fmt.Errorf("%w: %d HDR10+ frame reads in a row timed out after %s",
						errHDR10PlusStorageStalled, consecutiveTimeouts, frameSideDataProbeTimeout)
				}
				return nil
			})
		}
		if err := group.Wait(); err != nil {
			return result, err
		}
		if progress != nil && maxID > 0 {
			progress(result, min(100, float64(afterID)*100/float64(maxID)))
		}
		if rowCount < b.inner.batch {
			logHDR10PlusUnreadable(ctx, result)
			return result, nil
		}
	}
}

func (b *BloemHDR10PlusBackfiller) loadCandidates(ctx context.Context, afterID int) (candidates []hdr10PlusCandidate, lastID, rowCount int, err error) {
	args := []any{afterID, b.inner.batch, int64(hdr10PlusNoFrameRetryAfter / time.Second)}
	fallbackFilter := ""
	if cond, vals := fallbackroots.SkipsBackgroundReadsSQL("mf.file_path", len(args)+1); cond != "" {
		fallbackFilter = "\n\t\t  AND NOT " + cond
		args = append(args, vals...)
	}
	rows, err := b.inner.pool.Query(ctx, `
		SELECT mf.id, mf.file_path, mf.file_size, mf.file_modified_at, mf.video_tracks->0
		FROM media_files mf
		WHERE mf.id > $1
		  AND mf.missing_since IS NULL
		  AND mf.file_size IS NOT NULL
		  AND jsonb_typeof(mf.video_tracks) = 'array'
		  AND jsonb_typeof(mf.video_tracks->0) = 'object'
		  AND lower(COALESCE(mf.video_tracks->0->>'color_transfer', '')) LIKE '%smpte2084%'
		  AND NOT (mf.video_tracks->0 ?& ARRAY['hdr10_plus', 'frame_color_range'])
		  AND NOT EXISTS (
			SELECT 1 FROM hdr10_plus_backfill_no_frame nf
			WHERE nf.media_file_id = mf.id
			  AND nf.file_size = mf.file_size
			  AND nf.file_modified_at IS NOT DISTINCT FROM mf.file_modified_at
			  AND nf.read_at > now() - $3 * interval '1 second'
		  )`+fallbackFilter+`
		ORDER BY mf.id
		LIMIT $2`, args...)
	if err != nil {
		return nil, afterID, 0, fmt.Errorf("loading HDR10+ backfill candidates: %w", err)
	}
	defer rows.Close()
	lastID = afterID
	for rows.Next() {
		var c hdr10PlusCandidate
		if err := rows.Scan(&c.id, &c.path, &c.size, &c.modifiedAt, &c.trackJSON); err != nil {
			return nil, afterID, 0, fmt.Errorf("scanning HDR10+ backfill candidate: %w", err)
		}
		lastID = c.id
		rowCount++
		if err := json.Unmarshal(c.trackJSON, &c.track); err != nil {
			slog.WarnContext(ctx, "scanner: skipping file with an unreadable video track",
				"component", "scanner", "file_id", c.id, "error", err)
			continue
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, afterID, 0, fmt.Errorf("iterating HDR10+ backfill candidates: %w", err)
	}
	return candidates, lastID, rowCount, nil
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
		if rowCount < b.inner.batch {
			return result, nil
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
