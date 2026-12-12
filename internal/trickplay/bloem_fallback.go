package trickplay

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// addOrderClause is where bloemSkipFallbackAdd puts its condition: after the
// last condition of addSQL's WHERE, before its ORDER BY.
const addOrderClause = "\n\tORDER BY mf.id DESC"

// addShapeChanged fails the add step when the reconcile's second step is no
// longer addSQL, or addSQL no longer has the clause the condition goes
// before (an upstream merge changed them; the tests fail first). Failing
// closed queues nothing rather than every copy.
const addShapeChanged = `DO $$BEGIN RAISE EXCEPTION 'trickplay add step changed shape: fallback copies cannot be left out'; END$$`

// bloemSkipFallbackAdd returns the reconcile's add step (its second) with
// the files under a fallback root left out
// (fallbackroots.SkipsBackgroundReadsSQL), so no seek preview job is ever
// queued for one: making its sheets would read the whole file from storage
// where every read costs. With no fallback root it returns query and args
// unchanged.
func bloemSkipFallbackAdd(query string, args []any) (string, []any) {
	condition, values := fallbackroots.SkipsBackgroundReadsSQL("mf.file_path", len(args)+1)
	if condition == "" {
		return query, args
	}
	head, tail, found := strings.Cut(query, addOrderClause)
	if query != addSQL || !found {
		return addShapeChanged, nil
	}
	return head + "\n\t  AND NOT " + condition + addOrderClause + tail, append(append([]any(nil), args...), values...)
}

// bloemSkipFallbackFilter injects AND NOT SkipsBackgroundReadsSQL(col, ...)
// before anchor in query, returning query/args unchanged when no fallback root
// is registered. Used for claim, stale, and tone-map sweeps so pre-existing or
// regenerated fallback rows never loop hourly.
func bloemSkipFallbackFilter(query, col, anchor string, args []any) (string, []any) {
	condition, values := fallbackroots.SkipsBackgroundReadsSQL(col, len(args)+1)
	if condition == "" {
		return query, args
	}
	head, tail, found := strings.Cut(query, anchor)
	if !found {
		return query, args
	}
	return head + "\n\t  AND NOT " + condition + anchor + tail, append(append([]any(nil), args...), values...)
}

// errFallbackCopy is a claimed job whose file lies under a fallback root.
var errFallbackCopy = errors.New("file is a fallback copy; seek previews are not made from it")

// bloemSkipFallbackJob refuses a claimed job whose file lies under a
// fallback root before anything reads it. The add step queues none, but a
// row can predate the root or come from an administrator's regenerate. The
// refusal is an inputError, so the row is released without counting a
// failure and claimed again only after releaseDelay.
func bloemSkipFallbackJob(job *Job) error {
	if fallbackroots.SkipsBackgroundReads(job.FilePath) {
		return &inputError{err: errFallbackCopy}
	}
	return nil
}

// bloemClaim runs Repository.claim with fallback-root files left out when any
// fallback root is registered, keeping Silo's claim query untouched.
func (r *Repository) bloemClaim(ctx context.Context, db reconcileConn, owner string, lease time.Duration, among []int) (*Job, bool, error) {
	if len(fallbackroots.Default().Roots()) == 0 {
		return nil, false, nil
	}
	var job Job
	leaseToken := owner + ":" + rand.Text()
	var videoTracks []byte
	var container, codec *string
	var hdr *bool
	var duration *int
	claimSQL := `
		WITH next AS (
			SELECT t.media_file_id FROM public.media_file_trickplay t
			JOIN public.media_files mf ON mf.id = t.media_file_id
			JOIN public.media_folders f ON f.id = mf.media_folder_id
			WHERE t.state = 'pending' AND t.available_at <= now() AND t.recipe_version <= $3
			  AND ($4::bigint[] IS NULL OR t.media_file_id = ANY($4))
			  AND f.trickplay_enabled AND f.enabled IS NOT FALSE AND lower(btrim(f.type)) = ANY($5::text[])
			  AND mf.missing_since IS NULL AND mf.probe_updated_at IS NOT NULL AND mf.duration > 0
			  AND jsonb_typeof(mf.video_tracks) = 'array' AND jsonb_array_length(mf.video_tracks) > 0
			ORDER BY (t.available_at = '-infinity'::timestamptz) DESC, t.media_file_id DESC
			LIMIT 1
			FOR UPDATE OF t SKIP LOCKED
		)
		UPDATE public.media_file_trickplay t
		SET state = 'running', lease_owner = $1, lease_expires_at = now() + make_interval(secs => $2),
		    work_revision = NULL, source_size = mf.file_size, source_hash = mf.file_hash,
		    source_duration = mf.duration, recipe_version = $3, updated_at = now(),
		    observed_sidecar_fp = NULLIF(t.observed_sidecar_fp, ''),
		    damaged_failures = CASE WHEN t.source_size IS DISTINCT FROM mf.file_size
		        OR (t.source_hash IS NOT NULL AND mf.file_hash IS NOT NULL AND t.source_hash <> mf.file_hash)
		        OR abs(COALESCE(t.source_duration, 0) - COALESCE(mf.duration, 0)) > 2
		        THEN 0 ELSE t.damaged_failures END
		FROM next, public.media_files mf JOIN public.media_folders f ON f.id = mf.media_folder_id
		WHERE t.media_file_id = next.media_file_id AND mf.id = t.media_file_id
		  AND f.trickplay_enabled AND f.enabled IS NOT FALSE AND lower(btrim(f.type)) = ANY($5::text[])
		  AND mf.missing_since IS NULL AND mf.probe_updated_at IS NOT NULL AND mf.duration > 0
		  AND jsonb_typeof(mf.video_tracks) = 'array' AND jsonb_array_length(mf.video_tracks) > 0
		RETURNING t.media_file_id, mf.file_path, mf.container, mf.codec_video, mf.duration, mf.hdr,
		          COALESCE(mf.video_tracks, '[]'::jsonb), t.failure_count, t.lease_owner,
		          NOT f.trickplay_generate, t.observed_sidecar_fp, t.evaluated_sidecar_fp,
		          COALESCE(t.sidecar_status, '')`
	claimArgs := []any{leaseToken, lease.Seconds(), AlgorithmVersion, among, videoLibraryTypes}
	claimSQL, claimArgs = bloemSkipFallbackFilter(claimSQL, "mf.file_path", "\n\t\t\tORDER BY (t.available_at = '-infinity'::timestamptz) DESC, t.media_file_id DESC", claimArgs)
	err := db.QueryRow(ctx, claimSQL, claimArgs...).Scan(
		&job.FileID, &job.FilePath, &container, &codec, &duration, &hdr, &videoTracks, &job.Failures, &job.LeaseToken,
		&job.ImportOnly, &job.ObservedSidecarFP, &job.EvaluatedSidecarFP, &job.SidecarStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, true, nil
	}
	if err != nil {
		return nil, true, fmt.Errorf("claim trickplay work: %w", err)
	}
	if container != nil {
		job.Container = *container
	}
	if codec != nil {
		job.Codec = *codec
	}
	if duration != nil {
		job.DurationSeconds = *duration
	}
	job.HDR = hdr != nil && *hdr
	if err := json.Unmarshal(videoTracks, &job.VideoTracks); err != nil {
		job.VideoTracks = nil
	}
	return &job, true, nil
}
