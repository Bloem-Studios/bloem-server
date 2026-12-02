package bloeminsights

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// The media_transport values of a playback plan (docs/direct-connections-api.md,
// "Media Transport"). A plan without the field is regular.
const (
	MediaTransportDirect  = "direct"
	MediaTransportRegular = "regular"
)

// planSessionIDs keeps the ids that can name a playback plan: a plan's
// session id is a UUID. Others (Jellyfin and Audiobookshelf sessions) have
// no plan to read.
func planSessionIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// PlanTransports reads the media_transport of the current plan of each
// given session that has a live playback attempt: direct or regular. A
// session without one is absent.
func (s *Store) PlanTransports(ctx context.Context, sessionIDs []string) (map[string]string, error) {
	out := map[string]string{}
	ids := planSessionIDs(sessionIDs)
	if s == nil || s.pool == nil || len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT session_id::text, current_plan ->> 'media_transport'
		FROM playback_v3_attempts WHERE session_id = ANY($1::text[]::uuid[]) AND stopped_at IS NULL`, ids)
	if err != nil {
		return nil, fmt.Errorf("read plan transports: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var media *string
		if err := rows.Scan(&id, &media); err != nil {
			return nil, err
		}
		out[id] = MediaTransportRegular
		if media != nil && *media == MediaTransportDirect {
			out[id] = MediaTransportDirect
		}
	}
	return out, rows.Err()
}

// ApplyPlanTransports brings each given live record up to its session's
// current plan: the plan's media_transport is read and, where it differs
// from the record's, stored. A direct plan shows as udp, the class the
// end-of-play facts give a Direct play. Leaving direct takes latest, the
// class of the session's latest media request. Switching between two known
// transports marks the record as changed. A record that has ended keeps
// what its end-of-play facts said.
func (s *Store) ApplyPlanTransports(ctx context.Context, latest map[string]Transport) error {
	if s == nil || s.pool == nil || len(latest) == 0 {
		return nil
	}
	all := make([]string, 0, len(latest))
	for id := range latest {
		all = append(all, id)
	}
	ids := planSessionIDs(all)
	if len(ids) == 0 {
		return nil
	}
	classes := make([]string, len(ids))
	for i, id := range ids {
		classes[i] = string(latest[id])
	}
	_, err := s.pool.Exec(ctx, `
		WITH plan AS (
			SELECT a.session_id::text AS session_id,
			       CASE WHEN a.current_plan ->> 'media_transport' = 'direct' THEN 'direct' ELSE 'regular' END AS media
			FROM playback_v3_attempts a
			WHERE a.session_id = ANY($1::text[]::uuid[]) AND a.stopped_at IS NULL
		), latest AS (
			SELECT * FROM unnest($1::text[], $2::text[]) AS l(session_id, class)
		)
		UPDATE bloem_stream_records r SET
			media_transport = plan.media,
			transport_changed = r.transport_changed OR r.media_transport <> '',
			viewer_transport = CASE
				WHEN plan.media = 'direct' THEN 'udp'
				WHEN r.media_transport = 'direct' THEN latest.class
				ELSE r.viewer_transport END
		FROM plan JOIN latest USING (session_id)
		WHERE r.session_id = plan.session_id AND r.ended_at IS NULL AND r.media_transport <> plan.media`,
		ids, classes)
	if err != nil {
		return fmt.Errorf("apply plan transports: %w", err)
	}
	return nil
}
