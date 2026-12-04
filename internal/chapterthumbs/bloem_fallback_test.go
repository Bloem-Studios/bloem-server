package chapterthumbs

import (
	"context"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// A file under a fallback root gets no chapter or marker images: nothing
// reads it, and it is deferred, without a failure counted, so the backfill
// list moves on to other files instead of listing it every sweep.
func TestProcessRequestSkipsAFallbackCopy(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 9, Path: "/fb/tv"}}))
	now := time.Unix(1_700_000_000, 0).UTC()
	newService := func(path string) (*Service, *testFileRepo, *int) {
		repo := &testFileRepo{file: &models.MediaFile{
			ID: 42, MediaFolderID: 9, FilePath: path,
			Chapters: []models.MediaChapter{{Index: 0, StartSeconds: 0, EndSeconds: 10}},
		}}
		reads := new(int)
		return &Service{
			fileRepo:   repo,
			folderRepo: &testFolderRepo{folder: &models.MediaFolder{ID: 9, Enabled: true, ChapterThumbnailsEnabled: true}},
			clock:      func() time.Time { return now },
			extractFrameFunc: func(context.Context, *models.MediaFile, float64, string) ([]byte, string, error) {
				*reads++
				return []byte("frame"), "", nil
			},
			uploadChapterThumbnailFunc: func(context.Context, int, int, []byte) (string, string, error) {
				return "chapter-images/42/0/w300.webp", "thumbhash", nil
			},
		}, repo, reads
	}

	service, repo, reads := newService("/fb/tv/Show/Season 01/Show - S01E01.mkv")
	if _, err := service.processRequest(context.Background(), ChapterThumbnailRequest{FileID: 42}, true); err != nil {
		t.Fatal(err)
	}
	if *reads != 0 || repo.updateCalls != 0 {
		t.Fatalf("the copy was read (%d frames, %d updates)", *reads, repo.updateCalls)
	}
	if len(repo.failureUpdates) != 0 {
		t.Fatalf("deferrals = %+v, want none (SQL filters fallback roots directly without sticky retry penalties)", repo.failureUpdates)
	}
	if _, err := service.ExtractStill(context.Background(), repo.file, 5); err == nil {
		t.Fatal("ExtractStill should skip fallback copies")
	}
	if *reads != 0 {
		t.Fatalf("ExtractStill read fallback copy (%d frames)", *reads)
	}

	service, _, reads = newService("/media/tv/Show/Season 01/Show - S01E01.mkv")
	if _, err := service.processRequest(context.Background(), ChapterThumbnailRequest{FileID: 42}, true); err != nil {
		t.Fatal(err)
	}
	if *reads == 0 {
		t.Fatal("a primary file got no chapter image")
	}
}
