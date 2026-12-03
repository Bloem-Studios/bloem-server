package catalog

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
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
		_, _ = pool.Exec(ctx, `DELETE FROM episodes WHERE series_id = $1`, f.series)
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

// passing lists, in ID order, the present files of the movie (or the
// episode) that pass MediaFileAccessSQL.
func (f *fallbackSQLFixture) passing(t *testing.T, column, id string, filter AccessFilter) []int64 {
	t.Helper()
	conditions, args := MediaFileAccessSQL("mf", filter, []any{id})
	conditions = append([]string{"mf." + column + " = $1", "mf.missing_since IS NULL"}, conditions...)
	rows, err := f.pool.Query(context.Background(), `SELECT mf.id FROM media_files mf WHERE `+strings.Join(conditions, " AND ")+` ORDER BY mf.id`, args...)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// playableUnderCeiling reports whether episode passes
// EpisodePlayableUnderCeilingSQL for a viewer capped at 1080p.
func (f *fallbackSQLFixture) playableUnderCeiling(t *testing.T, episode string) bool {
	t.Helper()
	args := []any{episode}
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
	if m, e := count(AccessFilter{}); m != 1 || e != 1 {
		t.Fatalf("counts with the movie primary file in trouble = %d/%d, want 1/1 (the copy stands in)", m, e)
	}
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.movieFallback}) {
		t.Fatalf("movie files with its primary file in trouble = %v, want the copy %d", got, f.movieFallback)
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
	if !f.playableUnderCeiling(t, f.episode) {
		t.Fatal("episode with a 720p primary is not playable")
	}
	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = $1`, f.episodePrimary)
	if f.playableUnderCeiling(t, f.episode) {
		t.Fatal("episode whose only version under the cap is a hidden copy counts as playable")
	}
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = $1`, f.episodePrimary)
	if !f.playableUnderCeiling(t, f.episode) {
		t.Fatal("episode with the primary missing and a 1080p copy is not playable")
	}
}

// A multi-episode primary (S01E01-E02) hides its multi-episode copy on the
// second episode too, which only the spanning branches serve: the badge, and
// playability under a ceiling.
func TestSpannedFallbackCopyHidden(t *testing.T) {
	f := newFallbackSQLFixture(t)
	second := f.episode + "-e02"
	f.exec(t, `INSERT INTO episodes (content_id, series_id, season_number, episode_number, title) VALUES ($1, $2, 1, 2, 'Second')`, second, f.series)
	f.exec(t, `UPDATE media_files SET multi_episode_start = 1, multi_episode_end = 2 WHERE episode_id = $1`, f.episode)
	badge := func() string {
		got, err := NewItemRepository(f.pool).ListOverlaySummaries(context.Background(), []string{second}, AccessFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if got[second] == nil {
			return ""
		}
		return got[second].Resolution
	}

	if got := badge(); got != "720p" {
		t.Fatalf("spanned badge = %q, want the primary's 720p", got)
	}
	if !f.playableUnderCeiling(t, second) {
		t.Fatal("spanned episode with a 720p primary is not playable")
	}
	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = $1`, f.episodePrimary)
	if f.playableUnderCeiling(t, second) {
		t.Fatal("spanned episode whose only version under the cap is a hidden copy counts as playable")
	}
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = $1`, f.episodePrimary)
	if got := badge(); got != "1080p" {
		t.Fatalf("spanned badge with the primary missing = %q, want the copy's 1080p", got)
	}
	if !f.playableUnderCeiling(t, second) {
		t.Fatal("spanned episode with the primary missing and a 1080p copy is not playable")
	}
}

// A capped viewer gets no play target for a movie or episode whose only
// version under the cap is a hidden copy, as Silo gives none for a 4K-only
// item; uncapped viewers, and capped ones once the copy is the version, do.
func TestPlayableTargetsSkipHiddenCopyUnderCeiling(t *testing.T) {
	f := newFallbackSQLFixture(t)
	movie := PlayableTargetInput{ContentID: f.movie, Type: "movie"}
	episode := PlayableTargetInput{ContentID: f.episode, Type: "episode"}
	targets := func(access AccessFilter) (string, string) {
		t.Helper()
		got, err := NewPlayableTargetResolver(f.pool).Resolve(context.Background(), PlayableTargetQuery{
			UserID: 1, ProfileID: "fallback-sql-test", Items: []PlayableTargetInput{movie, episode}, Access: access,
		})
		if err != nil {
			t.Fatal(err)
		}
		return got[movie.Key()], got[episode.Key()]
	}
	capped := AccessFilter{MaxPlaybackQuality: "1080p", DisabledLibraryIDs: []int{f.otherLibrary}}

	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = ANY($1)`, []int64{f.moviePrimary, f.episodePrimary})
	if m, e := targets(AccessFilter{}); m != f.movie || e != f.episode {
		t.Fatalf("uncapped targets = %q/%q, want both", m, e)
	}
	if m, e := targets(capped); m != "" || e != "" {
		t.Fatalf("capped targets = %q/%q, want none (only the hidden copies are under the cap)", m, e)
	}
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = ANY($1)`, []int64{f.moviePrimary, f.episodePrimary})
	if m, e := targets(capped); m != f.movie || e != f.episode {
		t.Fatalf("capped targets with the primaries missing = %q/%q, want both (the copies are the versions)", m, e)
	}
}

// A capped viewer sees no Recently Added TV arrival for an episode whose
// only version under the cap is a hidden copy; uncapped viewers, and capped
// ones once the copy is the version, do.
func TestRecentTVSkipsHiddenCopyUnderCeiling(t *testing.T) {
	f := newFallbackSQLFixture(t)
	arrived := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	f.exec(t, `INSERT INTO media_item_libraries (content_id, media_folder_id, first_seen_at) VALUES ($1, $2, $3)`, f.series, f.library, arrived)
	f.exec(t, `INSERT INTO episode_libraries (episode_id, media_folder_id, first_seen_at) VALUES ($1, $2, $3)`, f.episode, f.library, arrived)
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = f.pool.Exec(ctx, `DELETE FROM episode_libraries WHERE episode_id = $1`, f.episode)
		_, _ = f.pool.Exec(ctx, `DELETE FROM media_item_libraries WHERE content_id = $1`, f.series)
	})
	arrivals := func(access AccessFilter) int {
		t.Helper()
		repo := NewRecentTVRepository(f.pool)
		q := RecentTVQuery{LibraryIDs: []int{f.library}, Access: access, Limit: 10}
		newest, _, err := repo.ListNewest(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		plain, _, _, err := repo.List(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if len(newest) != len(plain) {
			t.Fatalf("ListNewest = %d targets, List = %d", len(newest), len(plain))
		}
		return len(plain)
	}
	capped := AccessFilter{MaxPlaybackQuality: "1080p", DisabledLibraryIDs: []int{f.otherLibrary}}

	f.exec(t, `UPDATE media_files SET resolution = '2160p' WHERE id = $1`, f.episodePrimary)
	if n := arrivals(AccessFilter{}); n != 1 {
		t.Fatalf("uncapped arrivals = %d, want 1", n)
	}
	if n := arrivals(capped); n != 0 {
		t.Fatalf("capped arrivals = %d, want none (only the hidden copy is under the cap)", n)
	}
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = $1`, f.episodePrimary)
	if n := arrivals(capped); n != 1 {
		t.Fatalf("capped arrivals with the primary missing = %d, want 1 (the copy is the version)", n)
	}
}

// A primary in trouble (folder or file) hides behind a healthy copy the
// viewer can reach by library, as HideFallbackVersionsFor does; it stays
// when the copy is in trouble too or out of the viewer's reach.
func TestTroubledPrimaryHiddenBehindCopySQL(t *testing.T) {
	f := newFallbackSQLFixture(t)
	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.library, Root: f.primaryRoot}, "test")
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.movieFallback}) {
		t.Fatalf("movie files with the primary folder in trouble = %v, want the copy %d", got, f.movieFallback)
	}
	if got := f.passing(t, "episode_id", f.episode, AccessFilter{}); len(got) != 1 || got[0] == f.episodePrimary {
		t.Fatalf("episode files with the primary folder in trouble = %v, want the copy alone", got)
	}
	if movie, episode := f.badges(t, AccessFilter{}); movie != "1080p" || episode != "1080p" {
		t.Fatalf("badges = %q/%q, want the copies' 1080p", movie, episode)
	}

	// Both in trouble: the primary alone, never two versions that cannot play.
	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.library, Root: f.fallbackDir}, "test")
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.moviePrimary}) {
		t.Fatalf("movie files with both folders in trouble = %v, want the primary %d", got, f.moviePrimary)
	}
	// A copy in trouble whose primary is missing stays: the last version.
	f.exec(t, `UPDATE media_files SET missing_since = now() WHERE id = $1`, f.moviePrimary)
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.movieFallback}) {
		t.Fatalf("movie files with the primary missing and the copy in trouble = %v, want the copy %d", got, f.movieFallback)
	}
	f.exec(t, `UPDATE media_files SET missing_since = NULL WHERE id = $1`, f.moviePrimary)

	// A copy the viewer cannot reach leaves the primary.
	f.tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(f.tracker)
	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.library, Root: f.primaryRoot}, "test")
	f.exec(t, `UPDATE media_files SET media_folder_id = $1 WHERE id = $2`, f.otherLibrary, f.movieFallback)
	if got := f.passing(t, "content_id", f.movie, AccessFilter{DisabledLibraryIDs: []int{f.otherLibrary}}); !slices.Equal(got, []int64{f.moviePrimary}) {
		t.Fatalf("movie files with the copy out of reach = %v, want the primary %d", got, f.moviePrimary)
	}
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.movieFallback}) {
		t.Fatalf("movie files for a viewer reaching the copy = %v, want the copy %d", got, f.movieFallback)
	}

	// Once the trouble clears, the primary hides the copy again.
	storagetrouble.SetDefault(storagetrouble.New(storagetrouble.Options{}))
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.moviePrimary}) {
		t.Fatalf("movie files after the trouble cleared = %v, want the primary %d", got, f.moviePrimary)
	}
}

// A copy in trouble beside a primary in trouble is hidden, also when a
// healthy copy stands in for the primary, as HideFallbackVersionsFor does.
func TestTroubledCopyHiddenBesideTroubledPrimarySQL(t *testing.T) {
	f := newFallbackSQLFixture(t)
	healthyCopy := f.insertFile(t, f.movie, "", f.library, f.fallbackDir+"/Movie/Movie copy.mkv", "1080p")
	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.library, Root: f.primaryRoot}, "test")
	for range 2 {
		f.tracker.RecordFileFailure(int(f.movieFallback), "")
	}
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{healthyCopy}) {
		t.Fatalf("movie files = %v, want the healthy copy %d alone", got, healthyCopy)
	}
}

// A multipart movie never loses a part: part 1's primary in trouble hides
// behind part 1's copy, and part 2's healthy primary hides only part 2's copy.
func TestMultipartTroubleKeepsEveryPartSQL(t *testing.T) {
	f := newFallbackSQLFixture(t)
	f.exec(t, `UPDATE media_files SET presentation_part_index = 1, presentation_part_total = 2 WHERE id = ANY($1)`,
		[]int64{f.moviePrimary, f.movieFallback})
	part2 := f.insertFile(t, f.movie, "", f.library, f.primaryRoot+"/Movie/Movie part2.mkv", "720p")
	copy2 := f.insertFile(t, f.movie, "", f.library, f.fallbackDir+"/Movie/Movie part2.mkv", "1080p")
	f.exec(t, `UPDATE media_files SET presentation_part_index = 2, presentation_part_total = 2 WHERE id = ANY($1)`, []int64{part2, copy2})
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.moviePrimary, part2}) {
		t.Fatalf("healthy movie files = %v, want the primaries %d and %d", got, f.moviePrimary, part2)
	}
	for range 2 {
		f.tracker.RecordFileFailure(int(f.moviePrimary), "")
	}
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.movieFallback, part2}) {
		t.Fatalf("movie files with part 1's primary in trouble = %v, want part 1's copy %d and part 2's primary %d", got, f.movieFallback, part2)
	}
}

// Folder trouble in a library without a fallback root changes nothing: no
// copy can stand in there, and the condition binds none of its roots.
func TestTroubleOutsideFallbackLibrariesIgnoredSQL(t *testing.T) {
	f := newFallbackSQLFixture(t)
	f.exec(t, `UPDATE media_files SET media_folder_id = $1 WHERE id = $2`, f.otherLibrary, f.moviePrimary)
	f.tracker.MarkFolder(storagetrouble.Folder{LibraryID: f.otherLibrary, Root: f.primaryRoot}, "test")
	if got := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(got, []int64{f.moviePrimary}) {
		t.Fatalf("movie files = %v, want the primary %d (its library has no fallback root)", got, f.moviePrimary)
	}
}

// fallbackVersionFile is one file of TestFallbackHidingGoMatchesSQL's items:
// a copy (under the fallback root) or a primary, of a part (0 for a whole
// file).
type fallbackVersionFile struct {
	copy        bool
	part, total int
}

// HideFallbackVersions and fallbackHiddenCondition agree on every
// combination of troubled files of a single-file, a multipart, a mixed and a
// two-primary movie, with no folder in trouble, the primary folder in trouble
// in a library without a fallback root (ignored by both), and the fallback
// folder in trouble in the fallback library.
func TestFallbackHidingGoMatchesSQL(t *testing.T) {
	f := newFallbackSQLFixture(t)
	items := map[string][]fallbackVersionFile{
		"single":        {{}, {copy: true}, {copy: true}},
		"multipart":     {{part: 1, total: 2}, {part: 2, total: 2}, {copy: true, part: 1, total: 2}, {copy: true, part: 2, total: 2}},
		"mixed":         {{part: 1, total: 2}, {part: 2, total: 2}, {copy: true}},
		"two primaries": {{}, {}, {copy: true}},
	}
	folders := map[string]*storagetrouble.Folder{
		"no folder":                        nil,
		"primary folder, other library":    {LibraryID: f.otherLibrary, Root: f.primaryRoot},
		"fallback folder, its own library": {LibraryID: f.library, Root: f.fallbackDir},
	}
	for name, specs := range items {
		f.exec(t, `DELETE FROM media_files WHERE content_id = $1`, f.movie)
		files := make([]*models.MediaFile, len(specs))
		for i, spec := range specs {
			root := f.primaryRoot
			if spec.copy {
				root = f.fallbackDir
			}
			file := &models.MediaFile{ContentID: f.movie, MediaFolderID: f.library, FilePath: root + "/Movie/" + strconv.Itoa(i) + ".mkv",
				Resolution: "1080p", PresentationPartIndex: spec.part, PresentationPartTotal: spec.total}
			file.ID = int(f.insertFile(t, f.movie, "", f.library, file.FilePath, file.Resolution))
			f.exec(t, `UPDATE media_files SET presentation_part_index = NULLIF($1, 0), presentation_part_total = NULLIF($2, 0) WHERE id = $3`,
				spec.part, spec.total, file.ID)
			files[i] = file
		}
		for folderName, folder := range folders {
			for mask := range 1 << len(files) {
				f.tracker = storagetrouble.New(storagetrouble.Options{})
				storagetrouble.SetDefault(f.tracker)
				if folder != nil {
					f.tracker.MarkFolder(*folder, "test")
				}
				for i, file := range files {
					if mask&(1<<i) != 0 {
						f.tracker.RecordFileFailure(file.ID, file.FilePath)
						f.tracker.RecordFileFailure(file.ID, file.FilePath)
					}
				}
				var goIDs []int64
				covered := map[int]bool{}
				for _, file := range HideFallbackVersions(files) {
					goIDs = append(goIDs, int64(file.ID))
					covered[file.PresentationPartIndex] = true
				}
				for part := 1; part <= 2 && !covered[0]; part++ {
					if !covered[part] && slices.ContainsFunc(specs, func(s fallbackVersionFile) bool { return s.part == part }) {
						t.Errorf("%s, %s, troubled files mask %04b: part %d lost its last file", name, folderName, mask, part)
					}
				}
				slices.Sort(goIDs)
				if sqlIDs := f.passing(t, "content_id", f.movie, AccessFilter{}); !slices.Equal(goIDs, sqlIDs) {
					t.Errorf("%s, %s, troubled files mask %04b: Go keeps %v, SQL %v", name, folderName, mask, goIDs, sqlIDs)
				}
			}
		}
	}
}
