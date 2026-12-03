package intromarkers

import (
	"context"
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// fallbackListRepo lists fixed candidates; movies come in pages.
type fallbackListRepo struct {
	introRepository
	candidates []Candidate
	movies     []Candidate
	pages      int
}

func (r *fallbackListRepo) list() ([]Candidate, error) { return slices.Clone(r.candidates), nil }

func (r *fallbackListRepo) ListEligibleCandidatePage(context.Context, *episodeCandidateCursor, int) ([]Candidate, *episodeCandidateCursor, error) {
	c, err := r.list()
	return c, &episodeCandidateCursor{seasonID: "s"}, err
}

func (r *fallbackListRepo) ListCandidatesForEpisode(context.Context, string) ([]Candidate, error) {
	return r.list()
}

func (r *fallbackListRepo) ListCandidatesForGroup(context.Context, int, string, string) ([]Candidate, error) {
	return r.list()
}

func (r *fallbackListRepo) ListChapterSilenceBackfillCandidates(context.Context, int, Config, string) ([]Candidate, error) {
	return r.list()
}

func (r *fallbackListRepo) ListMovieCandidatesForItem(context.Context, string) ([]Candidate, error) {
	return r.list()
}

func (r *fallbackListRepo) ListMovieCandidatesForFile(context.Context, int) ([]Candidate, error) {
	return r.list()
}

// ListMovieCandidates pages r.movies by file ID, as the cursor does.
func (r *fallbackListRepo) ListMovieCandidates(_ context.Context, _ string, after *movieCandidateCursor, limit int) ([]Candidate, *movieCandidateCursor, error) {
	r.pages++
	start := 0
	if after != nil {
		start = after.fileID
	}
	end := min(len(r.movies), start+limit)
	page := slices.Clone(r.movies[start:end])
	if len(page) == 0 {
		return page, nil, nil
	}
	return page, &movieCandidateCursor{fileID: end}, nil
}

func fileIDs(candidates []Candidate) []int {
	ids := make([]int, len(candidates))
	for i, c := range candidates {
		ids[i] = c.FileID
	}
	return ids
}

func TestAnalyzerListsNoFallbackCopies(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	inner := &fallbackListRepo{candidates: []Candidate{
		{FileID: 1, FilePath: "/media/tv/a.mkv"},
		{FileID: 2, FilePath: "/fb/tv/a.mkv"},
		{FileID: 3, FilePath: "/media/tv/b.mkv"},
	}}
	analyzer := &Analyzer{repo: inner}
	SkipFallbackCopies(analyzer)
	SkipFallbackCopies(analyzer) // wraps once
	if wrapped, ok := analyzer.repo.(FallbackCandidates); !ok || wrapped.introRepository != inner {
		t.Fatalf("the analyzer lists candidates through %T", analyzer.repo)
	}
	ctx := context.Background()
	want := []int{1, 3}
	lists := map[string]func() ([]Candidate, error){
		"page": func() ([]Candidate, error) {
			c, _, err := analyzer.repo.ListEligibleCandidatePage(ctx, nil, 1)
			return c, err
		},
		"episode": func() ([]Candidate, error) { return analyzer.repo.ListCandidatesForEpisode(ctx, "e") },
		"group":   func() ([]Candidate, error) { return analyzer.repo.ListCandidatesForGroup(ctx, 2, "s", "g") },
		"silence": func() ([]Candidate, error) {
			return analyzer.repo.ListChapterSilenceBackfillCandidates(ctx, 10, Config{}, "n")
		},
		"movie item": func() ([]Candidate, error) { return analyzer.repo.ListMovieCandidatesForItem(ctx, "m") },
		"movie file": func() ([]Candidate, error) { return analyzer.repo.ListMovieCandidatesForFile(ctx, 2) },
	}
	for name, list := range lists {
		got, err := list()
		if err != nil || !slices.Equal(fileIDs(got), want) {
			t.Errorf("%s: %v %v, want %v", name, fileIDs(got), err, want)
		}
	}
}

// The nightly movie pass stops at a short page, so a page the copies thin
// out is filled from the pages after it: the pass sees every primary.
func TestMovieCandidatePagesSkipFallbackCopies(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	var movies []Candidate
	for id := range 10 {
		path := "/media/movies/m.mkv"
		if id < 6 {
			path = "/fb/movies/m.mkv" // the copies come first, as a fresh grab would
		}
		movies = append(movies, Candidate{FileID: id, FilePath: path})
	}
	inner := &fallbackListRepo{movies: movies}
	repo := FallbackCandidates{inner}
	ctx := context.Background()

	fallbackroots.SetDefault(nil)
	page, next, err := repo.ListMovieCandidates(ctx, "n", nil, 3)
	if err != nil || !slices.Equal(fileIDs(page), []int{0, 1, 2}) || next == nil || next.fileID != 3 || inner.pages != 1 {
		t.Fatalf("with no registry: %v %+v %v after %d pages, want the inner page", fileIDs(page), next, err, inner.pages)
	}

	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	var seen []int
	var after *movieCandidateCursor
	for {
		page, next, err := repo.ListMovieCandidates(ctx, "n", after, 3)
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, fileIDs(page)...)
		if len(page) < 3 {
			break
		}
		after = next
	}
	if !slices.Equal(seen, []int{6, 7, 8, 9}) {
		t.Fatalf("the movie pass saw %v, want the primaries 6..9", seen)
	}
}

// silenceListRepo lists r.silence's first limit candidates, as the silence
// backfill query does: files with no attempt first, so copies that never
// get one stay at the head.
type silenceListRepo struct {
	introRepository
	silence []Candidate
	calls   int
}

func (r *silenceListRepo) ListChapterSilenceBackfillCandidates(_ context.Context, limit int, _ Config, _ string) ([]Candidate, error) {
	r.calls++
	return slices.Clone(r.silence[:min(limit, len(r.silence))]), nil
}

// The silence backfill takes the first limit files and has no cursor, so a
// list the copies thinned out is asked again for more: the copies at its
// head never starve the primaries behind them.
func TestSilenceBackfillCandidatesSkipFallbackCopies(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	var silence []Candidate
	for id := range 8 {
		path := "/media/tv/e.mkv"
		if id < 5 {
			path = "/fb/tv/e.mkv"
		}
		silence = append(silence, Candidate{FileID: id, FilePath: path})
	}
	inner := &silenceListRepo{silence: silence}
	repo := FallbackCandidates{inner}
	ctx := context.Background()

	got, err := repo.ListChapterSilenceBackfillCandidates(ctx, 2, Config{}, "n")
	if err != nil || !slices.Equal(fileIDs(got), []int{0, 1}) || inner.calls != 1 {
		t.Fatalf("with no registry: %v %v after %d calls, want the inner list", fileIDs(got), err, inner.calls)
	}
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	for limit, want := range map[int][]int{2: {5, 6}, 3: {5, 6, 7}, 10: {5, 6, 7}} {
		got, err := repo.ListChapterSilenceBackfillCandidates(ctx, limit, Config{}, "n")
		if err != nil || !slices.Equal(fileIDs(got), want) {
			t.Errorf("limit %d: %v %v, want the primaries %v", limit, fileIDs(got), err, want)
		}
	}
}
