package scanner

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

func storageMangaEntry(series, chapter, title, seriesTitle, index string) *storagev1.Entry {
	return &storagev1.Entry{Id: "chapter/" + series + "/" + chapter, Name: chapter + ".cbz", LogicalPath: "manga/" + series + "/" + chapter + ".cbz",
		Kind: storagev1.EntryKind_ENTRY_KIND_FILE, Size: 2048, ModifiedUnixNano: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixNano(),
		Revision: "bwmanga-v1:" + chapter, Ebook: &storagev1.EbookMetadata{Title: title, Authors: []string{"Dan O'Bannon"}, Series: seriesTitle, SeriesIndex: index, PageCount: 20}}
}

// Two series that share a title and a chapter title stay apart: each chapter
// is its own item, linked to its own directory's series, and publishing the
// page again changes nothing.
func TestPublishStorageMangaLinksChaptersToTheirDirectorysSeriesDB(t *testing.T) {
	pool, s, folder, location := storageEbookFixture(t)
	ctx := context.Background()
	folder.Type = "manga"
	if _, err := pool.Exec(ctx, `UPDATE media_folders SET type = 'manga' WHERE id = $1`, folder.ID); err != nil {
		t.Fatal(err)
	}
	entries := []*storagev1.Entry{
		storageMangaEntry("alien-1979", "a1", "Alien #1", "Alien", "1"),
		storageMangaEntry("alien-1979", "a2", "Alien #2", "Alien", "2"),
		storageMangaEntry("alien-2021", "b1", "Alien #1", "Alien", "1"),
		{Id: "epub/x", Name: "x.epub", LogicalPath: "manga/alien-1979/x.epub", Kind: storagev1.EntryKind_ENTRY_KIND_FILE, Revision: "r", Ebook: &storagev1.EbookMetadata{Title: "x"}},
	}
	publish := func(enrich bool) {
		t.Helper()
		var chapters []StorageEbook
		for _, e := range entries {
			if chapter, ok := StorageMangaChapterFromEntry(e); ok {
				chapters = append(chapters, chapter)
			}
		}
		if len(chapters) != 3 {
			t.Fatalf("chapters = %d, want the three CBZ entries", len(chapters))
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := s.PublishStorageMangaTx(ctx, tx, folder, location, 1, chapters, enrich); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	publish(false)
	first := storageMangaLinks(t, pool, folder.ID, location)
	if len(first) != 3 {
		t.Fatalf("linked chapters = %+v", first)
	}
	a1, a2, b1 := first["chapter/alien-1979/a1"], first["chapter/alien-1979/a2"], first["chapter/alien-2021/b1"]
	if a1.series != a2.series || a1.series == b1.series || a1.index != 1 || a2.index != 2 || a1.seriesStatus != "matched" {
		t.Fatalf("links = %+v", first)
	}
	var chapterItems, ebookSeries int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT f.content_id), count(es.content_id) FROM bloem_storage_file_refs r
		JOIN media_files f ON f.id = r.media_file_id LEFT JOIN ebook_series es ON es.content_id = f.content_id
		WHERE r.location_id = $1`, location.ID).Scan(&chapterItems, &ebookSeries); err != nil {
		t.Fatal(err)
	}
	if chapterItems != 3 || ebookSeries != 0 {
		t.Fatalf("chapter items = %d (want 3), ebook series rows = %d (want 0)", chapterItems, ebookSeries)
	}

	publish(true)
	if again := storageMangaLinks(t, pool, folder.ID, location); len(again) != 3 || again["chapter/alien-1979/a1"].series != a1.series || again["chapter/alien-2021/b1"].series != b1.series {
		t.Fatalf("republished links = %+v", again)
	}

	// A series whose chapters are gone is removed after the scan.
	if _, err := pool.Exec(ctx, `DELETE FROM media_items WHERE content_id IN (SELECT chapter_content_id FROM manga_chapters WHERE series_content_id = $1)`, b1.series); err != nil {
		t.Fatal(err)
	}
	removed, err := s.DeleteOrphanedStorageMangaSeries(ctx, folder.ID)
	if err != nil || removed != 1 {
		t.Fatalf("removed %d series, %v", removed, err)
	}
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM media_items WHERE content_id = ANY($1)`, []string{a1.series, b1.series}).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("series left = %d, %v", remaining, err)
	}
}

type storageMangaLink struct {
	series, seriesStatus string
	index                float64
}

// storageMangaLinks maps each chapter entry of the location to its series.
func storageMangaLinks(t *testing.T, pool *pgxpool.Pool, folderID int, location storagesource.Location) map[string]storageMangaLink {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT r.entry_id, mc.series_content_id, s.status, mc.chapter_index
		FROM bloem_storage_file_refs r JOIN media_files f ON f.id = r.media_file_id
		JOIN manga_chapters mc ON mc.chapter_content_id = f.content_id
		JOIN media_items s ON s.content_id = mc.series_content_id
		JOIN media_item_libraries m ON m.content_id = s.content_id AND m.media_folder_id = $1
		WHERE r.location_id = $2`, folderID, location.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]storageMangaLink{}
	for rows.Next() {
		var entry string
		var l storageMangaLink
		if err := rows.Scan(&entry, &l.series, &l.seriesStatus, &l.index); err != nil {
			t.Fatal(err)
		}
		out[entry] = l
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
