package downloads

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// The automatic download pick never takes a hidden fallback copy beside a
// healthy primary, not even for a viewer capped below the primary's quality
// whose history names the copy.
func TestAutomaticPickSkipsHiddenFallbackCopy(t *testing.T) {
	prev := fallbackroots.Default()
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: "/bloem-fallback-test/fallback"}}))
	t.Cleanup(func() { fallbackroots.SetDefault(prev) })

	primary := &models.MediaFile{ID: 1, ContentID: "movie", MediaFolderID: 1, FilePath: "/bloem-fallback-test/primary/Movie.mkv", Resolution: "2160p"}
	fallback := &models.MediaFile{ID: 2, ContentID: "movie", MediaFolderID: 1, FilePath: "/bloem-fallback-test/fallback/Movie.mkv", Resolution: "1080p"}
	store := &hintProgressStore{rows: map[string]userstore.WatchProgress{
		"movie": {UpdatedAt: "2026-12-01T10:00:00Z", LastFileID: new(2)},
		"e1":    {UpdatedAt: "2026-12-01T10:00:00Z", LastFileID: new(2)},
	}}
	files := []*models.MediaFile{primary, fallback}
	svc := &Service{fileRepo: episodeFiles{"movie": files, "e1": files}, progressStores: hintProgressStores{store}}

	for name, filter := range map[string]catalog.AccessFilter{"unrestricted": {}, "capped": {MaxPlaybackQuality: "1080p"}} {
		file, err := svc.resolveFile(context.Background(), 7, CreateRequest{ContentID: "movie", ProfileID: "p1", VersionFromHistory: true}, filter)
		if err != nil {
			t.Fatal(err)
		}
		if file.ID != primary.ID {
			t.Fatalf("%s: resolveFile = file %d, want the primary %d", name, file.ID, primary.ID)
		}
	}
}
