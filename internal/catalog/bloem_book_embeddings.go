package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/embeddingvectors"
)

const (
	bloemVideoOnlySemanticCoverageEligibleByTypeSQL = `
SELECT mi.type, COUNT(*) AS eligible
FROM media_items mi
WHERE ` + catalogSearchExcludeMangaChaptersSQL + `
  AND ($1::text[] IS NULL OR mi.type = ANY($1))
  AND mi.status = 'matched'
  AND mi.type NOT IN ('audiobook', 'ebook')
GROUP BY mi.type`

	bloemVideoOnlySemanticCoverageVectorizedByTypeSQL = `
SELECT mi.type, COUNT(*) AS vectorized
FROM media_item_embeddings e
JOIN media_items mi ON mi.content_id = e.media_item_id
WHERE ` + catalogSearchExcludeMangaChaptersSQL + `
  AND ($1::text[] IS NULL OR mi.type = ANY($1))
  AND mi.status = 'matched'
  AND mi.type NOT IN ('audiobook', 'ebook')
  AND ($2 = '' OR e.model = $2)
GROUP BY mi.type`
)

// bloemBookEmbeddingsDisabled checks server_settings on a real *pgxpool.Pool.
// Non-pool unit-test fakes keep Silo's default behavior (books enabled).
func bloemBookEmbeddingsDisabled(ctx context.Context, q any) (bool, error) {
	pool, ok := q.(*pgxpool.Pool)
	if !ok || pool == nil {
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

// bloemCatalogSemanticCoverageByType excludes ebooks and audiobooks from
// semantic search coverage counts when bloem.recommendations.embed_books_enabled
// is false so unscoped searches keep semantic search active for movies and series.
func bloemCatalogSemanticCoverageByType(ctx context.Context, q coverageQuerier, itemTypes []string, model string) ([]catalogTypeCoverage, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, q)
	if err != nil {
		return nil, true, err
	}
	if !disabled {
		return nil, false, nil
	}

	typeFilter := normalizeCatalogSearchItemTypes(itemTypes)
	var typeArg any
	if len(typeFilter) > 0 {
		typeArg = typeFilter
	}

	coverage := make(map[string]*catalogTypeCoverage)
	order := make([]string, 0)
	upsert := func(mediaType string) *catalogTypeCoverage {
		if row, ok := coverage[mediaType]; ok {
			return row
		}
		row := &catalogTypeCoverage{Type: mediaType}
		coverage[mediaType] = row
		order = append(order, mediaType)
		return row
	}

	eligibleRows, err := q.Query(ctx, bloemVideoOnlySemanticCoverageEligibleByTypeSQL, typeArg)
	if err != nil {
		return nil, true, fmt.Errorf("query semantic coverage eligible counts: %w", err)
	}
	if err := scanCoverageCounts(eligibleRows, func(mediaType string, eligible int) {
		upsert(mediaType).Eligible = eligible
	}); err != nil {
		return nil, true, fmt.Errorf("scan semantic coverage eligible counts: %w", err)
	}

	vectorRows, err := q.Query(ctx, bloemVideoOnlySemanticCoverageVectorizedByTypeSQL, typeArg, model)
	if err != nil {
		return nil, true, fmt.Errorf("query semantic coverage vectorized counts: %w", err)
	}
	if err := scanCoverageCounts(vectorRows, func(mediaType string, vectorized int) {
		upsert(mediaType).Vectorized = vectorized
	}); err != nil {
		return nil, true, fmt.Errorf("scan semantic coverage vectorized counts: %w", err)
	}

	out := make([]catalogTypeCoverage, 0, len(order))
	for _, mediaType := range order {
		out = append(out, *coverage[mediaType])
	}
	return out, true, nil
}

// bloemCountCatalogSearchVectorDocuments mirrors bloemCatalogSemanticCoverageByType
// for the summed vector-document status count when book embeddings are disabled.
func bloemCountCatalogSearchVectorDocuments(ctx context.Context, q coverageQuerier, itemTypes []string, model string) (int, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, q)
	if err != nil {
		return 0, true, err
	}
	if !disabled {
		return 0, false, nil
	}
	var typeArg any
	if typeFilter := normalizeCatalogSearchItemTypes(itemTypes); len(typeFilter) > 0 {
		typeArg = typeFilter
	}
	var count int
	if err := q.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM media_item_embeddings e
		JOIN media_items mi ON mi.content_id = e.media_item_id
		WHERE `+catalogSearchExcludeMangaChaptersSQL+`
		  AND ($1::text[] IS NULL OR mi.type = ANY($1))
		  AND mi.status = 'matched'
		  AND mi.type NOT IN ('audiobook', 'ebook')
		  AND ($2 = '' OR e.model = $2)
	`, typeArg, model).Scan(&count); err != nil {
		return 0, true, fmt.Errorf("count catalog search vector documents: %w", err)
	}
	return count, true, nil
}

// bloemLoadCatalogSearchVectors omits ebook and audiobook vectors from
// Meilisearch indexing batches while bloem.recommendations.embed_books_enabled
// is false, even if stale book rows have not yet been purged from Postgres.
func bloemLoadCatalogSearchVectors(ctx context.Context, pool *pgxpool.Pool, contentIDs []string, model string) (map[string][]float32, bool, error) {
	disabled, err := bloemBookEmbeddingsDisabled(ctx, pool)
	if err != nil {
		return nil, true, err
	}
	if !disabled {
		return nil, false, nil
	}
	contentIDs = compactNonEmptyStrings(contentIDs)
	if pool == nil || len(contentIDs) == 0 {
		return nil, true, nil
	}
	rows, err := pool.Query(ctx, `
		SELECT e.media_item_id, e.embedding::halfvec
		FROM media_item_embeddings e
		JOIN media_items mi ON mi.content_id = e.media_item_id
		WHERE e.media_item_id = ANY($1)
		  AND mi.type NOT IN ('audiobook', 'ebook')
		  AND ($2 = '' OR e.model = $2)
	`, contentIDs, model)
	if err != nil {
		return nil, true, fmt.Errorf("load catalog search vectors: %w", err)
	}
	defer rows.Close()

	vectors := make(map[string][]float32, len(contentIDs))
	for rows.Next() {
		var contentID string
		var vector pgvector.HalfVector
		if err := rows.Scan(&contentID, &vector); err != nil {
			return nil, true, fmt.Errorf("scan catalog search vector: %w", err)
		}
		canonical, err := embeddingvectors.EnsureCanonicalDimensions(vector.Slice())
		if err != nil {
			return nil, true, fmt.Errorf("canonicalize catalog search vector for %s: %w", contentID, err)
		}
		vectors[contentID] = canonical
	}
	if err := rows.Err(); err != nil {
		return nil, true, fmt.Errorf("iterate catalog search vectors: %w", err)
	}
	return vectors, true, nil
}
