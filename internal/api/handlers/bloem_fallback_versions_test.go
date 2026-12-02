package handlers

import (
	"slices"
	"strconv"
	"strings"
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

// An episode whose only healthy primary is above the viewer's quality ceiling
// is left out of the season list, as with no copy: its hidden HD copy does not
// make it playable, and it never shows files.
func TestEpisodeCardIgnoresHiddenFallbackForQualityCappedViewer(t *testing.T) {
	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: "/bloem-fallback-test/fallback"}}))
	storagetrouble.SetDefault(nil)
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})
	h := &ItemsHandler{fileRepo: ceilingTestFiles{byEpisode: map[string][]*models.MediaFile{
		"e1": {
			{ID: 1, MediaFolderID: 1, FilePath: "/bloem-fallback-test/primary/Show/S01E01 2160p.mkv", Resolution: "2160p"},
			{ID: 2, MediaFolderID: 1, FilePath: "/bloem-fallback-test/fallback/Show/S01E01.mkv", Resolution: "1080p"},
		},
	}}}
	episodes := []*models.Episode{{ContentID: "e1"}}

	got := h.buildEpisodeResponses(t.Context(), ItemViewer{Access: catalog.AccessFilter{MaxPlaybackQuality: "1080p"}}, episodes)
	if len(got) != 0 {
		t.Fatalf("capped viewer episodes = %+v, want e1 left out", got)
	}
	got = h.buildEpisodeResponses(t.Context(), ItemViewer{Access: catalog.AccessFilter{}}, episodes)
	var files []string
	for _, ep := range got {
		for _, file := range ep.Files {
			files = append(files, ep.ContentID+":"+strconv.Itoa(file.FileID))
		}
	}
	if strings.Join(files, ",") != "e1:1" {
		t.Fatalf("unrestricted episode files = %v, want only the primary e1:1", files)
	}
}
