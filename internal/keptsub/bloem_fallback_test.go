package keptsub

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

type fallbackEpisodes struct{}

func (fallbackEpisodes) GetByID(_ context.Context, id string) (*models.Episode, error) {
	return &models.Episode{ContentID: id, SeriesID: "series", SeasonNumber: 1, EpisodeNumber: 1}, nil
}

func (fallbackEpisodes) ListAdjacentInSeries(context.Context, string, int, int) ([]*models.Episode, error) {
	return []*models.Episode{
		{ContentID: "e1", SeriesID: "series", SeasonNumber: 1, EpisodeNumber: 1},
		{ContentID: "e2", SeriesID: "series", SeasonNumber: 1, EpisodeNumber: 2},
	}, nil
}

// fallbackEpisodeFiles lists the next episode's files as the scanner
// repository does, by id: the copy was cataloged first.
type fallbackEpisodeFiles []*models.MediaFile

func (f fallbackEpisodeFiles) GetByEpisodeID(context.Context, string) ([]*models.MediaFile, error) {
	return f, nil
}

// The next episode's file is the version the catalog shows: its primary
// while the primary is healthy, even when the copy under a fallback root has
// the lower id. Without a registry the first file of the library wins, as in
// Silo.
func TestNextEpisodeFilePicksThePrimaryOverAFallbackCopy(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	copyFile := &models.MediaFile{ID: 7, EpisodeID: "e2", MediaFolderID: 2, FilePath: "/fb/tv/e2.mkv"}
	primary := &models.MediaFile{ID: 9, EpisodeID: "e2", MediaFolderID: 2, FilePath: "/media/tv/e2.mkv"}
	playing := &models.MediaFile{ID: 3, EpisodeID: "e1", MediaFolderID: 2, FilePath: "/media/tv/e1.mkv"}
	next := NextEpisodeFile(fallbackEpisodes{}, fallbackEpisodeFiles{copyFile, primary})

	fallbackroots.SetDefault(nil)
	if got, err := next(context.Background(), playing); err != nil || got != copyFile {
		t.Fatalf("with no registry: next file %+v, %v; want the first, as Silo picks", got, err)
	}
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	if got, err := next(context.Background(), playing); err != nil || got != primary {
		t.Fatalf("next file %+v, %v; want the primary, not the fallback copy", got, err)
	}
}
