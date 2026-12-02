package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// fallbackSQLFixture is one movie and one episode, each with a 720p primary
// file and a 1080p copy under a fallback root, in one library.
type fallbackSQLFixture struct {
	pool                     *pgxpool.Pool
	library, otherLibrary    int
	primaryRoot, fallbackDir string
	movie, series, episode   string
	moviePrimary             int64
	movieFallback            int64
	episodePrimary           int64
	tracker                  *storagetrouble.Tracker
}

// newFallbackSQLFixture seeds the fixture and installs a fallback registry
// holding its fallback root and an empty storage-trouble tracker.
func newFallbackSQLFixture(t *testing.T) *fallbackSQLFixture {
	t.Helper()
	pool := newTestPool(t)
	ctx := context.Background()
	id := uuid.NewString()
	base := "/bloem-fallback-sql-test/" + id
	f := &fallbackSQLFixture{
		pool:        pool,
		primaryRoot: base + "/primary",
		fallbackDir: base + "/fallback",
		movie:       "fbsql-movie-" + id,
		series:      "fbsql-series-" + id,
		episode:     "fbsql-episode-" + id,
	}
	for _, folder := range []*int{&f.library, &f.otherLibrary} {
		if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('mixed', $1, TRUE) RETURNING id`,
			"fbsql-"+uuid.NewString()).Scan(folder); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM media_files WHERE file_path LIKE $1`, base+"/%")
		_, _ = pool.Exec(ctx, `DELETE FROM episodes WHERE content_id = $1`, f.episode)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = ANY($1)`, []string{f.movie, f.series})
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = ANY($1)`, []int{f.library, f.otherLibrary})
	})
	if _, err := pool.Exec(ctx, `INSERT INTO media_items (content_id, type, title, status, genres)
		VALUES ($1, 'movie', 'Fallback Movie', 'matched', '{}'), ($2, 'series', 'Fallback Series', 'matched', '{}')`, f.movie, f.series); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO episodes (content_id, series_id, season_number, episode_number, title)
		VALUES ($1, $2, 1, 1, 'Pilot')`, f.episode, f.series); err != nil {
		t.Fatal(err)
	}
	f.moviePrimary = f.insertFile(t, f.movie, "", f.library, f.primaryRoot+"/Movie/Movie.mkv", "720p")
	f.movieFallback = f.insertFile(t, f.movie, "", f.library, f.fallbackDir+"/Movie/Movie.mkv", "1080p")
	f.episodePrimary = f.insertFile(t, f.series, f.episode, f.library, f.primaryRoot+"/Show/S01E01.mkv", "720p")
	f.insertFile(t, f.series, f.episode, f.library, f.fallbackDir+"/Show/S01E01.mkv", "1080p")

	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	f.tracker = storagetrouble.New(storagetrouble.Options{})
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: f.library, Path: f.fallbackDir}}))
	storagetrouble.SetDefault(f.tracker)
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})
	return f
}

func (f *fallbackSQLFixture) insertFile(t *testing.T, contentID, episodeID string, library int, path, resolution string) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO media_files (content_id, episode_id, media_folder_id, file_path, resolution)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5) RETURNING id`, contentID, episodeID, library, path, resolution).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *fallbackSQLFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// badges returns the overlay resolution badge of the movie and the episode.
func (f *fallbackSQLFixture) badges(t *testing.T, filter AccessFilter) (movie, episode string) {
	t.Helper()
	got, err := NewItemRepository(f.pool).ListOverlaySummaries(context.Background(), []string{f.movie, f.episode}, filter)
	if err != nil {
		t.Fatal(err)
	}
	if s := got[f.movie]; s != nil {
		movie = s.Resolution
	}
	if s := got[f.episode]; s != nil {
		episode = s.Resolution
	}
	return movie, episode
}

// countFiles counts the movie's (or the episode's) files that pass
// MediaFileAccessSQL, as a version count does.
func (f *fallbackSQLFixture) countFiles(t *testing.T, column, id string, filter AccessFilter) int {
	t.Helper()
	conditions, args := MediaFileAccessSQL("mf", filter, []any{id})
	conditions = append([]string{"mf." + column + " = $1", "mf.missing_since IS NULL"}, conditions...)
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM media_files mf WHERE `+strings.Join(conditions, " AND "), args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFallbackHiddenConditionEmptyWithoutRoots(t *testing.T) {
	prev := fallbackroots.Default()
	t.Cleanup(func() { fallbackroots.SetDefault(prev) })
	bound := 0
	bind := func(any) int { bound++; return bound }
	for _, registry := range []*fallbackroots.Registry{nil, fallbackroots.NewRegistry(nil)} {
		fallbackroots.SetDefault(registry)
		if got := fallbackHiddenCondition("mf", AccessFilter{DisabledLibraryIDs: []int{3}}, bind); got != "" || bound != 0 {
			t.Fatalf("fallbackHiddenCondition = %q with %d binds, want nothing", got, bound)
		}
		if got := mediaFileAccessConditions("mf", AccessFilter{}, bind); len(got) != 0 || bound != 0 {
			t.Fatalf("mediaFileAccessConditions = %q with %d binds, want nothing", got, bound)
		}
	}
}

// Overlay badges come from the primary while it is present and healthy, and
// from the fallback copy once the primary is gone or in trouble.
func TestOverlaySummariesHideFallbackCopy(t *testing.T) {
	f := newFallbackSQLFixture(t)
	if movie, episode := f.badges(t, AccessFilter{}); movie != "720p" || episode != "720p" {
		t.Fatalf("badges = %q/%q, want the primaries' 720p", movie, episode)
	}

	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.library, Root: f.primaryRoot}, "test")
	if movie, episode := f.badges(t, AccessFilter{}); movie != "1080p" || episode != "1080p" {
		t.Fatalf("badges with the primary folder in trouble = %q/%q, want the copies' 1080p", movie, episode)
	}

	f.tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(f.tracker)
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = ANY($1)`, []int64{f.moviePrimary, f.episodePrimary})
	if movie, episode := f.badges(t, AccessFilter{}); movie != "1080p" || episode != "1080p" {
		t.Fatalf("badges with the primaries missing = %q/%q, want the copies' 1080p", movie, episode)
	}
}

// A version count includes the copy only when no primary the viewer may
// reach by library is present and healthy. The quality cap is not a reason
// to count it.
func TestFallbackCopyCountedOnlyWithoutHealthyPrimary(t *testing.T) {
	f := newFallbackSQLFixture(t)
	count := func(filter AccessFilter) (movie, episode int) {
		return f.countFiles(t, "content_id", f.movie, filter), f.countFiles(t, "episode_id", f.episode, filter)
	}
	if m, e := count(AccessFilter{}); m != 1 || e != 1 {
		t.Fatalf("counts = %d/%d, want 1/1", m, e)
	}
	// A primary above the viewer's cap still hides the copy.
	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = ANY($1)`, []int64{f.moviePrimary, f.episodePrimary})
	if m, e := count(AccessFilter{MaxPlaybackQuality: "1080p"}); m != 0 || e != 0 {
		t.Fatalf("capped counts = %d/%d, want 0/0", m, e)
	}

	// File-level trouble on the primary shows the copy.
	for range 2 {
		f.tracker.RecordFileFailure(int(f.moviePrimary), "")
	}
	if m, e := count(AccessFilter{}); m != 2 || e != 1 {
		t.Fatalf("counts with the movie primary file in trouble = %d/%d, want 2/1", m, e)
	}
	f.tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(f.tracker)

	// A primary in a library the viewer cannot reach does not hide the copy;
	// one in a library they can reach does.
	f.exec(t, `UPDATE media_files SET media_folder_id = $1 WHERE id = ANY($2)`, f.otherLibrary, []int64{f.moviePrimary, f.episodePrimary})
	if m, e := count(AccessFilter{DisabledLibraryIDs: []int{f.otherLibrary}}); m != 1 || e != 1 {
		t.Fatalf("counts with the primaries out of reach = %d/%d, want the copies 1/1", m, e)
	}
	if m, e := count(AccessFilter{AllowedLibraryIDs: []int{f.library}}); m != 1 || e != 1 {
		t.Fatalf("counts with only the copies' library allowed = %d/%d, want 1/1", m, e)
	}
	if m, e := count(AccessFilter{AllowedLibraryIDs: []int{f.library, f.otherLibrary}}); m != 1 || e != 1 {
		t.Fatalf("counts with both libraries allowed = %d/%d, want the primaries 1/1", m, e)
	}
	presentation := f.library
	if m, e := count(AccessFilter{ScopeFilesToLibrary: true, PresentationLibraryID: &presentation}); m != 2 || e != 2 {
		t.Fatalf("counts scoped to the copies' library = %d/%d, want 2/2 (the primaries are out of scope)", m, e)
	}
}

// An episode list for a capped viewer leaves out an episode whose only
// version under the cap is a hidden copy, and keeps it once the copy is
// the episode's version.
func TestEpisodePlayableUnderCeilingIgnoresHiddenCopy(t *testing.T) {
	f := newFallbackSQLFixture(t)
	playable := func() bool {
		t.Helper()
		args := []any{f.episode}
		cond := EpisodePlayableUnderCeilingSQL("$1::text", AccessFilter{MaxPlaybackQuality: "1080p"}, func(v any) int {
			args = append(args, v)
			return len(args)
		})
		var ok bool
		if err := f.pool.QueryRow(context.Background(), `SELECT `+cond, args...).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !playable() {
		t.Fatal("episode with a 720p primary is not playable")
	}
	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = $1`, f.episodePrimary)
	if playable() {
		t.Fatal("episode whose only version under the cap is a hidden copy counts as playable")
	}
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = $1`, f.episodePrimary)
	if !playable() {
		t.Fatal("episode with the primary missing and a 1080p copy is not playable")
	}
}
