package jellycompat

import (
	"context"
	"fmt"
	"testing"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// MediaSourceCount counts a copy under a fallback root only when the item
// has no present, healthy primary: one version with both present, and the
// copy as that one version once the primary is gone.
func TestMediaSourceCountHidesFallbackCopy(t *testing.T) {
	pool, suffix := jellyfin12CompatPool(t)
	base := fmt.Sprintf("/bloem-fallback-count-test/%d", suffix)
	movie := fmt.Sprintf("fbcount-movie-%d", suffix)
	var folderID int
	if err := pool.QueryRow(context.Background(), `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, TRUE) RETURNING id`, movie).Scan(&folderID); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM media_files WHERE content_id = $1`, movie)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = $1`, movie)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, folderID)
	})
	jellyfin12Exec(t, pool, `INSERT INTO media_items (content_id, type, title) VALUES ($1, 'movie', $1)`, movie)
	jellyfin12Exec(t, pool, `INSERT INTO media_files (content_id, media_folder_id, file_path) VALUES ($1, $2, $3)`, movie, folderID, base+"/primary/Movie.mkv")
	jellyfin12Exec(t, pool, `INSERT INTO media_files (content_id, media_folder_id, file_path) VALUES ($1, $2, $3)`, movie, folderID, base+"/fallback/Movie.mkv")

	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: folderID, Path: base + "/fallback"}}))
	storagetrouble.SetDefault(storagetrouble.New(storagetrouble.Options{}))
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})

	codec := NewResourceIDCodec()
	h := &ItemsHandler{codec: codec, browseRepo: catalog.NewBrowseRepository(pool), mapper: newMapper(codec, &config.Config{})}
	count := func() int {
		items := []baseItemDTO{{ID: codec.EncodeStringID(EncodedIDItem, movie), Type: "Movie"}}
		h.applyListFileFields(context.Background(), &Session{}, items, itemsQuery{requestedFields: map[string]bool{"mediasourcecount": true}})
		return items[0].MediaSourceCount
	}
	if got := count(); got != 1 {
		t.Fatalf("MediaSourceCount with primary and copy = %d, want 1", got)
	}
	jellyfin12Exec(t, pool, `UPDATE media_files SET missing_since = now() WHERE file_path = $1`, base+"/primary/Movie.mkv")
	if got := count(); got != 1 {
		t.Fatalf("MediaSourceCount with the primary missing = %d, want the copy's 1", got)
	}
	jellyfin12Exec(t, pool, `UPDATE media_files SET missing_since = now() WHERE file_path = $1`, base+"/fallback/Movie.mkv")
	if got := count(); got != 0 {
		t.Fatalf("MediaSourceCount with both missing = %d, want 0", got)
	}
}
