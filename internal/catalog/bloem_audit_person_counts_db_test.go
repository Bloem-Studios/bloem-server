package catalog

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A person's credit counts follow the viewer's library access: a viewer who
// can see one title crediting the person learns nothing about the titles in
// libraries it cannot reach or has disabled (Jellyfin person detail's
// MovieCount/SeriesCount/EpisodeCount).
func TestCountVisibleItemsByTypeFollowsViewerLibrariesDB(t *testing.T) {
	pool := newTestPool(t)
	ctx := t.Context()
	prefix := fmt.Sprintf("personcounts-%d", time.Now().UnixNano())
	var libA, libB int
	for _, id := range []*int{&libA, &libB} {
		if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`, prefix).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	a, b1, b2, sB := prefix+"-a", prefix+"-b1", prefix+"-b2", prefix+"-sb"
	person := time.Now().UnixNano()
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = ANY($1)`, []string{a, b1, b2, sB})
		_, _ = pool.Exec(ctx, `DELETE FROM people WHERE id = $1`, person)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = ANY($1)`, []int{libA, libB})
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO media_items (content_id, type, title, sort_title, status) VALUES
		($1, 'movie', $1, $1, 'unmatched'), ($2, 'movie', $2, $2, 'unmatched'),
		($3, 'movie', $3, $3, 'unmatched'), ($4, 'series', $4, $4, 'unmatched')`, a, b1, b2, sB)
	exec(`INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ($1, $5), ($2, $6), ($3, $6), ($4, $6)`, a, b1, b2, sB, libA, libB)
	exec(`INSERT INTO people (id, name) VALUES ($1, $2)`, person, prefix)
	exec(`INSERT INTO item_people (id, content_id, person_id, kind) VALUES
		($5, $1, $5, 0), ($5 + 1, $2, $5, 0), ($5 + 2, $3, $5, 0), ($5 + 3, $4, $5, 0)`, a, b1, b2, sB, person)

	repo := NewPersonRepository(pool)
	for _, tc := range []struct {
		name                string
		filter              AccessFilter
		wantMovie, wantShow int
	}{
		{"library A only", AccessFilter{AllowedLibraryIDs: []int{libA}}, 1, 0},
		{"library B disabled", AccessFilter{DisabledLibraryIDs: []int{libB}}, 1, 0},
		{"no library", AccessFilter{AllowedLibraryIDs: []int{}}, 0, 0},
		{"unrestricted", AccessFilter{}, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			counts, err := repo.CountVisibleItemsByType(ctx, person, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			if counts["movie"] != tc.wantMovie || counts["series"] != tc.wantShow {
				t.Fatalf("counts = %v, want movie=%d series=%d", counts, tc.wantMovie, tc.wantShow)
			}
		})
	}
}
