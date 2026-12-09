package historyimport

import (
	"context"
	"testing"
	"time"
)

// An import never writes watch state for a catalog item its profile may not
// open, and reports it exactly as an ID the catalog lacks, so the run summary
// cannot tell whether an item exists in a library the profile cannot see
// (2026-12-09 audit).
func TestImportTreatsItemsOutsideProfileAccessAsMissing(t *testing.T) {
	repo := limitsRepository(t)
	ctx := t.Context()
	queued, err := repo.EnqueueAdminRun(ctx, 1, AdminRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	claimed, claim, err := repo.claimAdminRun(ctx)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	type subject struct {
		userID    int
		profileID string
	}
	var resolved []subject
	service := checkpointService(ctx, repo)
	service.SetProfileAccess(func(_ context.Context, userID int, profileID string) (ContentAccess, error) {
		resolved = append(resolved, subject{userID, profileID})
		return func(_ context.Context, ids []string) (map[string]bool, error) {
			open := map[string]bool{}
			for _, id := range ids {
				open[id] = id != "movie"
			}
			return open, nil
		}, nil
	})
	service.executeRunWithClaim(claimed, &pagedProvider{records: checkpointRecords(time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)), stopAt: -1}, claim, true)

	got := runRow(t, repo, queued.ID)
	if got.Status != RunStatusCompleted || got.Matched != 1 || got.Unmatched != 2 {
		t.Fatalf("run = %s matched=%d unmatched=%d (%q), want completed with the episode matched and the movie unmatched",
			got.Status, got.Matched, got.Unmatched, got.ErrorMessage)
	}
	if len(resolved) == 0 || resolved[0] != (subject{claimed.UserID, claimed.ProfileID}) {
		t.Fatalf("access resolved for %+v, want the run's profile %d/%s", resolved, claimed.UserID, claimed.ProfileID)
	}
	reasons := map[string]string{}
	for _, sample := range got.UnmatchedSamples {
		reasons[sample.Title] = PublicUnmatchedReason(sample.Reason)
	}
	if reasons["Movie"] != unmatchedNotInLibrary || reasons["Missing"] != unmatchedNotInLibrary {
		t.Fatalf("public unmatched reasons = %q, want the inaccessible movie to read as the missing one", reasons)
	}
	var movieRows, episodeRows int
	if err := repo.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE media_item_id = 'movie'), count(*) FILTER (WHERE media_item_id = 'episode') FROM user_watch_progress`).
		Scan(&movieRows, &episodeRows); err != nil {
		t.Fatal(err)
	}
	if movieRows != 0 || episodeRows != 1 {
		t.Fatalf("progress rows: movie %d, episode %d; want none for the movie and one for the episode", movieRows, episodeRows)
	}
}

// A scoped matcher finds what a fallback ID names when the first ID's item is
// one the profile may not open, and reads an item it may not open as absent.
func TestScopedMatcherHidesItemsOutsideAccess(t *testing.T) {
	repo := fakeScopeRepo{
		media: map[string][]mediaLookupRow{
			"tmdb_id=1": {{ContentID: "hidden", Title: "Hidden"}},
			"imdb_id=2": {{ContentID: "open", Title: "Open"}},
		},
	}
	open := func(_ context.Context, ids []string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, id := range ids {
			out[id] = id == "open"
		}
		return out, nil
	}
	m := NewMatcher(repo)
	unscoped, _, _ := m.Match(t.Context(), Record{Kind: KindMovie, TMDBID: "1"})
	if unscoped == nil || unscoped.MediaItemID != "hidden" {
		t.Fatalf("unscoped match = %+v, want the hidden item", unscoped)
	}
	_, absentReason, _ := m.Match(t.Context(), Record{Kind: KindMovie, TMDBID: "3"})
	match, reason, err := m.ScopedTo(open).Match(t.Context(), Record{Kind: KindMovie, TMDBID: "1"})
	if err != nil || match != nil || PublicUnmatchedReason(reason) != PublicUnmatchedReason(absentReason) {
		t.Fatalf("scoped match of a hidden item = %+v %q %v, want unmatched like an absent ID (%q)", match, reason, err, absentReason)
	}
	match, _, err = m.ScopedTo(open).Match(t.Context(), Record{Kind: KindMovie, TMDBID: "1", IMDbID: "2"})
	if err != nil || match == nil || match.MediaItemID != "open" {
		t.Fatalf("scoped match with a fallback ID = %+v %v, want the open item", match, err)
	}
}

type fakeScopeRepo struct {
	media map[string][]mediaLookupRow
}

func (r fakeScopeRepo) MatchMediaByExternalID(_ context.Context, _, column, value string) ([]mediaLookupRow, error) {
	return r.media[column+"="+value], nil
}

func (fakeScopeRepo) MatchEpisodeByExternalID(context.Context, string, string) ([]mediaLookupRow, error) {
	return nil, nil
}

func (fakeScopeRepo) MatchEpisodeBySeriesExternalID(context.Context, string, string, int, int) ([]mediaLookupRow, error) {
	return nil, nil
}

func (fakeScopeRepo) MatchEpisodeBySeries(context.Context, string, int, int) (*Match, error) {
	return nil, nil
}

func (fakeScopeRepo) MatchEpisodesBySeries(context.Context, string, *int, *time.Time, []int) ([]Match, error) {
	return nil, nil
}
