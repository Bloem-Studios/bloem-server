package recommendations

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/embeddingvectors"
)

func TestBloemEmbedBooksSettingSwitchPostgres(t *testing.T) {
	pool := newEngineTestPool(t)
	ctx := t.Context()
	prefix := fmt.Sprintf("bloem-book-emb-%d-", time.Now().UnixNano())
	const model = "bloem-book-emb-test-model"

	cleanupRecoMediaItems(t, pool, prefix)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM server_settings WHERE key = $1`, config.EmbedBooksEnabledSettingKey)
	})

	movieID := prefix + "1-movie"
	ebookID := prefix + "2-ebook"
	audioID := prefix + "3-audiobook"
	seedRecoMediaItemTitled(t, pool, movieID, "movie", "matched", "Video Film")
	seedRecoMediaItemTitled(t, pool, ebookID, "ebook", "matched", "Sample Ebook")
	seedRecoMediaItemTitled(t, pool, audioID, "audiobook", "matched", "Sample Audiobook")

	repo := NewRepo(pool)

	setSwitch := func(val string) {
		t.Helper()
		if val == "" {
			if _, err := pool.Exec(ctx, `DELETE FROM server_settings WHERE key = $1`, config.EmbedBooksEnabledSettingKey); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO server_settings (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
		`, config.EmbedBooksEnabledSettingKey, val); err != nil {
			t.Fatal(err)
		}
	}

	// Default (unset): movies, ebooks, and audiobooks are all eligible.
	setSwitch("")
	ids, err := repo.ItemsNeedingEmbedding(ctx, model, prefix, 10)
	if err != nil {
		t.Fatalf("ItemsNeedingEmbedding(default): %v", err)
	}
	for _, want := range []string{movieID, ebookID, audioID} {
		if !slices.Contains(ids, want) {
			t.Fatalf("default ItemsNeedingEmbedding = %v, want %q included", ids, want)
		}
	}
	defaultTotal, err := repo.TotalMediaItemCount(ctx)
	if err != nil {
		t.Fatalf("TotalMediaItemCount(default): %v", err)
	}

	// Disabled ("false"): books are excluded from backfill, text-stale scans, and total count.
	setSwitch("false")
	ids, err = repo.ItemsNeedingEmbedding(ctx, model, prefix, 10)
	if err != nil {
		t.Fatalf("ItemsNeedingEmbedding(false): %v", err)
	}
	if !slices.Contains(ids, movieID) || slices.Contains(ids, ebookID) || slices.Contains(ids, audioID) {
		t.Fatalf("disabled ItemsNeedingEmbedding = %v, want only movie %q", ids, movieID)
	}

	disabledTotal, err := repo.TotalMediaItemCount(ctx)
	if err != nil {
		t.Fatalf("TotalMediaItemCount(false): %v", err)
	}
	if disabledTotal > defaultTotal-2 {
		t.Fatalf("disabled TotalMediaItemCount = %d, want at least 2 fewer than default %d", disabledTotal, defaultTotal)
	}

	// Even if stale book embeddings already exist, text-stale scans skip them while disabled.
	vec := make([]float32, embeddingvectors.CanonicalDimensions)
	vec[0] = 1
	for _, id := range []string{movieID, ebookID, audioID} {
		if err := repo.UpsertEmbedding(ctx, id, vec, model, "stale-canonical-text"); err != nil {
			t.Fatalf("UpsertEmbedding(%s): %v", id, err)
		}
	}
	candidates, err := repo.ListEmbeddingTextCandidates(ctx, prefix, model, 10)
	if err != nil {
		t.Fatalf("ListEmbeddingTextCandidates(false): %v", err)
	}
	var gotCandidateIDs []string
	for _, c := range candidates {
		gotCandidateIDs = append(gotCandidateIDs, c.MediaItemID)
	}
	if !slices.Contains(gotCandidateIDs, movieID) || slices.Contains(gotCandidateIDs, ebookID) || slices.Contains(gotCandidateIDs, audioID) {
		t.Fatalf("disabled ListEmbeddingTextCandidates = %v, want only movie %q", gotCandidateIDs, movieID)
	}

	// Re-enabled ("true"): books become eligible again immediately.
	setSwitch("true")
	candidates, err = repo.ListEmbeddingTextCandidates(ctx, prefix, model, 10)
	if err != nil {
		t.Fatalf("ListEmbeddingTextCandidates(true): %v", err)
	}
	gotCandidateIDs = nil
	for _, c := range candidates {
		gotCandidateIDs = append(gotCandidateIDs, c.MediaItemID)
	}
	for _, want := range []string{movieID, ebookID, audioID} {
		if !slices.Contains(gotCandidateIDs, want) {
			t.Fatalf("re-enabled ListEmbeddingTextCandidates = %v, want %q included", gotCandidateIDs, want)
		}
	}
}
