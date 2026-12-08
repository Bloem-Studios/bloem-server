package catalog

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/embeddingvectors"
)

func TestBloemEmbedBooksSwitchKeepsVideoSemanticCoverageReadyDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	prefix := fmt.Sprintf("bloem-book-cov-%d-", time.Now().UnixNano())
	const model = "bloem-book-cov-model"
	movieID := prefix + "movie"
	ebookID := prefix + "ebook"
	audioID := prefix + "audiobook"

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM server_settings WHERE key = $1`, config.EmbedBooksEnabledSettingKey)
		_, _ = pool.Exec(bg, `DELETE FROM media_items WHERE content_id LIKE $1`, prefix+"%")
	})

	for _, row := range []struct {
		id, typ string
	}{
		{movieID, "movie"},
		{ebookID, "ebook"},
		{audioID, "audiobook"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO media_items(content_id, type, title, status, genres) VALUES($1, $2, $1, 'matched', '{}')`, row.id, row.typ); err != nil {
			t.Fatal(err)
		}
	}

	rawVec := make([]float32, embeddingvectors.CanonicalDimensions)
	rawVec[0] = 1
	vec := pgvector.NewVector(rawVec)
	for _, id := range []string{movieID, ebookID} {
		if _, err := pool.Exec(ctx, `INSERT INTO media_item_embeddings(media_item_id, embedding, model, canonical_text) VALUES($1, $2, $3, 'text')`, id, vec, model); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO server_settings (key, value) VALUES ($1, 'false')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
	`, config.EmbedBooksEnabledSettingKey); err != nil {
		t.Fatal(err)
	}

	// Coverage excludes ebooks and audiobooks while disabled so unscoped search
	// keeps semantic search active for movies/series.
	cov, err := catalogSemanticCoverageByType(ctx, pool, nil, model)
	if err != nil {
		t.Fatalf("catalogSemanticCoverageByType(false): %v", err)
	}
	for _, row := range cov {
		if row.Type == "ebook" || row.Type == "audiobook" {
			t.Fatalf("disabled coverage unexpectedly included book type %+v", row)
		}
	}

	// Vector loader omits book vectors even when stale book rows still exist in Postgres.
	loaded, err := loadCatalogSearchVectors(ctx, pool, []string{movieID, ebookID, audioID}, model)
	if err != nil {
		t.Fatalf("loadCatalogSearchVectors(false): %v", err)
	}
	if _, ok := loaded[movieID]; !ok {
		t.Fatalf("expected movie vector to load, got keys %v", loaded)
	}
	if _, ok := loaded[ebookID]; ok {
		t.Fatalf("expected ebook vector to be omitted while disabled")
	}

	// Count of vectorized documents also excludes books while disabled.
	disabledCount, err := countCatalogSearchVectorDocuments(ctx, pool, []string{"ebook", "audiobook"}, model)
	if err != nil {
		t.Fatalf("countCatalogSearchVectorDocuments(false): %v", err)
	}
	if disabledCount != 0 {
		t.Fatalf("disabled book vector count = %d, want 0", disabledCount)
	}

	// Re-enabling immediately restores book vectors and coverage.
	if _, err := pool.Exec(ctx, `UPDATE server_settings SET value = 'true' WHERE key = $1`, config.EmbedBooksEnabledSettingKey); err != nil {
		t.Fatal(err)
	}
	loaded, err = loadCatalogSearchVectors(ctx, pool, []string{movieID, ebookID}, model)
	if err != nil {
		t.Fatalf("loadCatalogSearchVectors(true): %v", err)
	}
	if _, ok := loaded[ebookID]; !ok {
		t.Fatalf("expected ebook vector to load after re-enabling")
	}
	enabledCount, err := countCatalogSearchVectorDocuments(ctx, pool, []string{"ebook"}, model)
	if err != nil {
		t.Fatalf("countCatalogSearchVectorDocuments(true): %v", err)
	}
	if enabledCount < 1 {
		t.Fatalf("re-enabled ebook vector count = %d, want >= 1", enabledCount)
	}
}
