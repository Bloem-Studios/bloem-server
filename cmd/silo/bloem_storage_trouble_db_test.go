package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The recovery's question to the database: was a file of this library, under
// this root, marked missing during the trouble window (since, widened back by
// bloemStorageMissingMargin)? A file under a sibling root whose name starts
// like this one, a file of another library, and a mark from before the window
// all say no.
func TestBloemStorageMissingMarkedInDB(t *testing.T) {
	pool := multinodeTestPool(t)
	ctx := t.Context()
	suffix := time.Now().UnixNano()
	newLibrary := func(name string) int {
		t.Helper()
		var id int
		if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`,
			fmt.Sprintf("storage-missing-%s-%d", name, suffix)).Scan(&id); err != nil {
			t.Fatalf("seed library: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM media_files WHERE media_folder_id = $1`, id)
			_, _ = pool.Exec(context.Background(), `DELETE FROM media_folders WHERE id = $1`, id)
		})
		return id
	}
	library, other := newLibrary("a"), newLibrary("b")
	root := fmt.Sprintf("/mnt/storage-missing-%d/media", suffix)
	since := time.Now().Add(-10 * time.Minute)
	addFile := func(t *testing.T, libraryID int, path string, missingSince *time.Time) {
		t.Helper()
		var id int
		if err := pool.QueryRow(ctx, `INSERT INTO media_files (media_folder_id, file_path, file_size, missing_since) VALUES ($1, $2, 1, $3) RETURNING id`,
			libraryID, path, missingSince).Scan(&id); err != nil {
			t.Fatalf("seed file: %v", err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM media_files WHERE id = $1`, id) })
	}
	missing := bloemStorageMissingMarkedInDB(pool)
	ask := func(t *testing.T, libraryID int, root string) bool {
		t.Helper()
		marked, err := missing(ctx, libraryID, root, since)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		return marked
	}
	at := func(d time.Duration) *time.Time { return new(since.Add(d)) }

	// Present files, and marks that do not count, in place for every case.
	addFile(t, library, root+"/Present (2020)/present.mkv", nil)
	addFile(t, library, root+"/Old (2019)/old.mkv", at(-bloemStorageMissingMargin-time.Minute))
	addFile(t, library, root+"-other/Sibling (2021)/sibling.mkv", at(time.Minute))
	addFile(t, other, root+"/Elsewhere (2022)/elsewhere.mkv", at(time.Minute))
	if ask(t, library, root) {
		t.Fatal("no file under the root was marked missing in the window, but the query says one was")
	}
	if ask(t, library, root+"/") {
		t.Fatal("a root given with a trailing slash matched a file it does not hold")
	}

	t.Run("marked within the margin", func(t *testing.T) {
		addFile(t, library, root+"/Edge (2023)/edge.mkv", at(-bloemStorageMissingMargin/2))
		if !ask(t, library, root) {
			t.Fatal("a file marked missing just before the trouble began was not found")
		}
	})
	t.Run("marked during the trouble", func(t *testing.T) {
		addFile(t, library, root+"/Lost (2024)/lost.mkv", at(5*time.Minute))
		if !ask(t, library, root) || !ask(t, library, root+"/") {
			t.Fatal("a file marked missing during the trouble was not found")
		}
		if ask(t, library, root+"/Present (2020)") {
			t.Fatal("a narrower root found a file outside it")
		}
	})
}
