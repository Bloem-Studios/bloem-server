package handlers

import (
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// A fallback copy is never a quality or bandwidth alternate while the item
// has a present primary whose storage is not in trouble. Both alternates read
// their candidates from findAlternateFiles.
func TestQualityAlternatesExcludeFallback(t *testing.T) {
	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	tracker := storagetrouble.New(storagetrouble.Options{})
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: "/bloem-fallback-test/fallback"}}))
	storagetrouble.SetDefault(tracker)
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})

	source := &models.MediaFile{ID: 1, ContentID: "movie-1", MediaFolderID: 1, FilePath: "/bloem-fallback-test/primary/Movie/Movie 2160p.mkv", Resolution: "2160p", Bitrate: 40_000_000}
	fallback := &models.MediaFile{ID: 2, ContentID: "movie-1", MediaFolderID: 1, FilePath: "/bloem-fallback-test/fallback/Movie/Movie 1080p.mkv", Resolution: "1080p", Bitrate: 8_000_000}
	handler := &PlaybackHandler{FileVersionFetcher: testPlaybackFileVersionFetcher{byContent: map[string][]*models.MediaFile{"movie-1": {source, fallback}}}}
	settings := playback.PlannerSettingsV3{TranscodeEnabled: true}

	alternates, err := handler.findAlternateFiles(t.Context(), source, catalog.AccessFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(alternates) != 0 {
		t.Fatalf("alternates = %+v, want none: the 1080p file is a hidden fallback copy", alternates)
	}
	if lower := handler.lowerVersionV3(t.Context(), playback.StartRequestV3{}, source, settings, catalog.AccessFilter{}); lower != nil {
		t.Fatalf("lowerVersionV3 offered the fallback copy: %+v", lower)
	}

	// Once the primary's folder is in trouble the copy is an ordinary version.
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: "/bloem-fallback-test/primary"}, "test")
	alternates, err = handler.findAlternateFiles(t.Context(), source, catalog.AccessFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(alternates, func(f *models.MediaFile) bool { return f.ID == fallback.ID }) {
		t.Fatalf("alternates = %+v, want the fallback copy while the primary is in trouble", alternates)
	}
	if lower := handler.lowerVersionV3(t.Context(), playback.StartRequestV3{}, source, settings, catalog.AccessFilter{}); lower == nil {
		t.Fatal("lowerVersionV3 = nil, want the fallback copy while the primary is in trouble")
	}
}
