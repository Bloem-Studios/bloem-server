//go:build integration

package libraryingest

import (
	"testing"
)

// A manga library on a comics source, scanned through the real storage scan
// path: each directory of CBZ chapters becomes one series, other files are
// left out, and a series whose chapters are gone leaves the library.
func TestStorageScanPublishesMangaSeriesAndRemovesEmptyOnes(t *testing.T) {
	c := newCatalogScanOf(t, "manga", "manga-catalog")
	first := catalogDirectory{ID: "alien-1979", Ext: "cbz", Series: "Alien (1979)", Files: []catalogBook{
		{ID: "a1", Title: "Alien (1979) #1", Revision: "r1", Index: "1"},
		{ID: "a2", Title: "Alien (1979) #2", Revision: "r1", Index: "2"},
		{ID: "a3", Title: "Alien (1979) #3", Revision: "r1", Index: "3"},
	}}
	second := catalogDirectory{ID: "alien-2021", Ext: "cbz", Series: "Alien (2021)", Files: []catalogBook{{ID: "b1", Title: "Alien (1979) #1", Revision: "r1", Index: "1"}}}
	notes := catalogDirectory{ID: "notes", Ext: "epub", Series: "Notes", Files: []catalogBook{{ID: "n1", Title: "Notes", Revision: "r1"}}}
	type series struct {
		title, status string
		chapters      int
	}
	library := func() map[string]series {
		t.Helper()
		rows, err := c.pool.Query(t.Context(), `SELECT i.title, i.status, (SELECT count(*) FROM manga_chapters mc WHERE mc.series_content_id = i.content_id)
			FROM media_items i JOIN media_item_libraries m ON m.content_id = i.content_id
			WHERE m.media_folder_id = $1 AND i.type = 'manga'`, c.folder.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]series{}
		for rows.Next() {
			var s series
			if err := rows.Scan(&s.title, &s.status, &s.chapters); err != nil {
				t.Fatal(err)
			}
			out[s.title] = s
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}

	c.write(catalogSource{Directories: []catalogDirectory{first, second, notes}})
	if got := c.mustRun(); got.New != 4 {
		t.Fatalf("first scan = %+v, want the four chapters new", got)
	}
	got := library()
	// A comics source's series skip manga enrichment.
	if len(got) != 2 || got["Alien (1979)"] != (series{"Alien (1979)", "matched", 3}) || got["Alien (2021)"] != (series{"Alien (2021)", "matched", 1}) {
		t.Fatalf("series = %+v", got)
	}

	// A file is gone once two complete listings miss it; its chapter item and
	// the series it leaves empty go with it.
	c.write(catalogSource{Directories: []catalogDirectory{first, notes}})
	if got := c.mustRun(); got.ItemsDeleted != 0 || len(library()) != 2 {
		t.Fatalf("first scan without Alien (2021) = %+v, series %+v", got, library())
	}
	if got := c.mustRun(); got.Missing != 1 || got.ItemsDeleted != 2 {
		t.Fatalf("second scan without Alien (2021) = %+v, want its chapter and series removed", got)
	}
	if got := library(); len(got) != 1 || got["Alien (1979)"].chapters != 3 {
		t.Fatalf("series after Alien (2021) went away = %+v", got)
	}
}
