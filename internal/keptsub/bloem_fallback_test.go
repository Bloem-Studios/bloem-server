package keptsub

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// A playback start prefetches no subtitle track of a file under a fallback
// root: neither the playing file's nor the next episode's, which
// NextEpisodeFile can find under the root while its primary is healthy.
func TestPrefetchSkipsFallbackCopies(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	tracks := []models.SubtitleTrack{{Index: 2, Codec: "subrip", Language: "en"}}
	file := func(id int, path string) *models.MediaFile {
		return &models.MediaFile{ID: id, FilePath: path, SubtitleTracks: tracks}
	}
	targetsOf := func(playing, next *models.MediaFile) []prefetchTarget {
		p := &Prefetcher{next: func(context.Context, *models.MediaFile) (*models.MediaFile, error) { return next, nil }}
		return p.targets(context.Background(), PrefetchRequest{File: playing, Language: "en", LearnOverrideTags: true})
	}

	if got := targetsOf(file(1, "/media/tv/e1.mkv"), file(2, "/fb/tv/e2.mkv")); len(got) != 1 || got[0].path != "/media/tv/e1.mkv" {
		t.Fatalf("next episode under the root: targets %+v, want only the playing file's track", got)
	}
	if got := targetsOf(file(1, "/fb/tv/e1.mkv"), file(2, "/media/tv/e2.mkv")); len(got) != 1 || got[0].path != "/media/tv/e2.mkv" {
		t.Fatalf("playing a copy: targets %+v, want only the next episode's track", got)
	}
	fallbackroots.SetDefault(nil)
	if got := targetsOf(file(1, "/fb/tv/e1.mkv"), file(2, "/fb/tv/e2.mkv")); len(got) != 2 {
		t.Fatalf("with no registry: targets %+v, want both files' tracks", got)
	}
}
