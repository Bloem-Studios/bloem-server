package recommendations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/config"
)

// bloemVideoOnlyEmbeddingEligibilityWhereClause matches embed-eligible items
// when bloem.recommendations.embed_books_enabled is false: matched non-book
// items only. Non-vector recommendation queries keep Silo's full predicate.
const bloemVideoOnlyEmbeddingEligibilityWhereClause = "(mi.status = 'matched' AND mi.type NOT IN ('audiobook', 'ebook'))"

const bloemVideoOnlyItemsNeedingEmbeddingSQL = `
	SELECT mi.content_id
	FROM   media_items mi
	LEFT JOIN media_item_embeddings e ON e.media_item_id = mi.content_id
	WHERE  ` + bloemVideoOnlyEmbeddingEligibilityWhereClause + `
	  AND  (e.media_item_id IS NULL OR e.model != $1)
	  AND  ($2 = '' OR mi.content_id > $2)
	ORDER  BY mi.content_id
	LIMIT  $3
`

const bloemVideoOnlyEmbeddingTextCandidatesSQL = `
	WITH text_candidates AS (
		SELECT mi.content_id,
		       COALESCE(e.model, '') AS model,
		       COALESCE(e.canonical_text, '') AS canonical_text,
		       array_to_string(array_remove(ARRAY[
		           CASE
		               WHEN cardinality(COALESCE(mi.genres, ARRAY[]::text[])) > 0 AND COALESCE(mi.overview, '') <> ''
		                   THEN array_to_string(mi.genres, ', ') || ' ' || CASE WHEN mi.type = 'series' THEN 'TV series' ELSE 'movie' END || ' about ' || substr(mi.overview, 1, 1000)
		               WHEN cardinality(COALESCE(mi.genres, ARRAY[]::text[])) > 0
		                   THEN array_to_string(mi.genres, ', ') || ' ' || CASE WHEN mi.type = 'series' THEN 'TV series' ELSE 'movie' END
		               WHEN COALESCE(mi.overview, '') <> ''
		                   THEN CASE WHEN mi.type = 'series' THEN 'TV series' ELSE 'movie' END || '. ' || substr(mi.overview, 1, 1000)
		               ELSE NULL
		           END,
		           CASE WHEN COALESCE(mi.year, 0) > 0
		                THEN COALESCE(mi.title, '') || ' (' || mi.year::text || ')'
		                ELSE COALESCE(mi.title, '')
		           END,
		           CASE WHEN COALESCE(mi.content_rating, '') <> '' THEN 'Rated ' || mi.content_rating ELSE NULL END,
		           CASE WHEN COALESCE(mi.tagline, '') <> '' THEN '"' || mi.tagline || '"' ELSE NULL END,
		           CASE WHEN actors.names <> '' THEN 'Cast: ' || actors.names ELSE NULL END,
		           CASE WHEN directors.names <> '' THEN 'Directed by ' || directors.names ELSE NULL END,
		           CASE WHEN writers.names <> '' THEN 'Written by ' || writers.names ELSE NULL END,
		           CASE WHEN cardinality(COALESCE(mi.keywords, ARRAY[]::text[])) > 0 THEN 'Keywords: ' || array_to_string((mi.keywords)[1:5], ', ') ELSE NULL END,
		           CASE WHEN COALESCE(mi.original_language, '') <> '' THEN 'Original language: ' || mi.original_language ELSE NULL END,
		           CASE WHEN cardinality(COALESCE(mi.studios, ARRAY[]::text[])) > 0 THEN 'Studios: ' || array_to_string(mi.studios, ', ') ELSE NULL END,
		           CASE WHEN cardinality(COALESCE(mi.networks, ARRAY[]::text[])) > 0 THEN 'Network: ' || array_to_string(mi.networks, ', ') ELSE NULL END,
		           CASE WHEN cardinality(COALESCE(mi.countries, ARRAY[]::text[])) > 0 THEN 'Country: ' || array_to_string((mi.countries)[1:2], ', ') ELSE NULL END
		       ]::text[], NULL), '. ') AS current_text
		FROM   media_items mi
		LEFT JOIN media_item_embeddings e ON e.media_item_id = mi.content_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(string_agg(
				CASE WHEN ranked.character <> '' THEN ranked.name || ' as ' || ranked.character ELSE ranked.name END,
				', ' ORDER BY ranked.sort_order, ranked.name COLLATE "C", ranked.character COLLATE "C", ranked.person_id
			), '') AS names
			FROM (
				SELECT COALESCE(p.name, '') AS name,
				       COALESCE(ip.character, '') AS character,
				       ip.sort_order,
				       ip.person_id
				FROM item_people ip
				JOIN people p ON p.id = ip.person_id
				WHERE ip.content_id = mi.content_id
				  AND ip.kind = 1
				ORDER BY ip.sort_order, p.name COLLATE "C", COALESCE(ip.character, '') COLLATE "C", ip.person_id
				LIMIT 5
			) ranked
		) actors ON TRUE
		LEFT JOIN LATERAL (
			SELECT COALESCE(string_agg(COALESCE(p.name, ''), ', ' ORDER BY ip.sort_order, p.name COLLATE "C", COALESCE(ip.character, '') COLLATE "C", ip.person_id), '') AS names
			FROM item_people ip
			JOIN people p ON p.id = ip.person_id
			WHERE ip.content_id = mi.content_id
			  AND ip.kind = 2
		) directors ON TRUE
		LEFT JOIN LATERAL (
			SELECT COALESCE(string_agg(COALESCE(p.name, ''), ', ' ORDER BY ip.sort_order, p.name COLLATE "C", COALESCE(ip.character, '') COLLATE "C", ip.person_id), '') AS names
			FROM item_people ip
			JOIN people p ON p.id = ip.person_id
			WHERE ip.content_id = mi.content_id
			  AND ip.kind = 3
		) writers ON TRUE
		WHERE  ` + bloemVideoOnlyEmbeddingEligibilityWhereClause + `
		  AND  ($1 = '' OR mi.content_id > $1)
	)
	SELECT mi.content_id,
	       mi.model,
	       mi.canonical_text
	FROM   text_candidates mi
	WHERE  mi.model = $2
	  AND  mi.canonical_text IS DISTINCT FROM mi.current_text
	ORDER  BY mi.content_id
	LIMIT  $3
`

const bloemVideoOnlyTotalMediaItemCountSQL = `SELECT COUNT(*) FROM media_items mi WHERE ` + bloemVideoOnlyEmbeddingEligibilityWhereClause

// bloemBookEmbeddingsDisabled reports whether the administrator explicitly
// disabled ebook and audiobook embeddings via server_settings. Missing or any
// value other than "false" keeps Silo's default behavior (books embedded).
func bloemBookEmbeddingsDisabled(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	if pool == nil {
		return false, nil
	}
	var value string
	err := pool.QueryRow(ctx, `SELECT value FROM server_settings WHERE key = $1`, config.EmbedBooksEnabledSettingKey).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", config.EmbedBooksEnabledSettingKey, err)
	}
	return strings.EqualFold(strings.TrimSpace(value), "false"), nil
}

func (r *Repo) bloemItemsNeedingEmbedding(ctx context.Context, currentModel, afterID string, limit int) ([]string, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, r.pool)
	if err != nil {
		return nil, true, err
	}
	if !disabled {
		return nil, false, nil
	}
	rows, err := r.pool.Query(ctx, bloemVideoOnlyItemsNeedingEmbeddingSQL, currentModel, afterID, limit)
	if err != nil {
		return nil, true, fmt.Errorf("items needing embedding: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, true, fmt.Errorf("scanning content_id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, true, fmt.Errorf("iterating items needing embedding: %w", err)
	}
	return ids, true, nil
}

func (r *Repo) bloemListEmbeddingTextCandidates(ctx context.Context, afterID, currentModel string, limit int) ([]EmbeddingTextCandidate, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, r.pool)
	if err != nil {
		return nil, true, err
	}
	if !disabled {
		return nil, false, nil
	}
	rows, err := r.pool.Query(ctx, bloemVideoOnlyEmbeddingTextCandidatesSQL, afterID, currentModel, limit)
	if err != nil {
		return nil, true, fmt.Errorf("embedding text candidates: %w", err)
	}
	defer rows.Close()

	var candidates []EmbeddingTextCandidate
	for rows.Next() {
		var candidate EmbeddingTextCandidate
		if err := rows.Scan(&candidate.MediaItemID, &candidate.Model, &candidate.CanonicalText); err != nil {
			return nil, true, fmt.Errorf("scanning embedding text candidate: %w", err)
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, true, fmt.Errorf("iterating embedding text candidates: %w", err)
	}
	return candidates, true, nil
}

func (r *Repo) bloemTotalMediaItemCount(ctx context.Context) (int, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, r.pool)
	if err != nil {
		return 0, true, err
	}
	if !disabled {
		return 0, false, nil
	}
	var count int
	if err := r.pool.QueryRow(ctx, bloemVideoOnlyTotalMediaItemCountSQL).Scan(&count); err != nil {
		return 0, true, fmt.Errorf("total media item count: %w", err)
	}
	return count, true, nil
}
