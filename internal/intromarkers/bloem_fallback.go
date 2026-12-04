package intromarkers

import (
	"context"
	"slices"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// FallbackCandidates lists the analyzer's candidates without the files
// under a fallback root (fallbackroots.SkipsBackgroundReads). Intro and
// credits detection fingerprint minutes of a file's audio, and a season
// group fingerprints every episode in it, so a copy that stayed in the lists
// would be read from storage where every read costs, even by a lazy analysis
// that a primary's playback started. With no fallback root every list is the
// repository's own.
type FallbackCandidates struct {
	introRepository
}

// WithoutFallbackCopies returns repo's candidate lists as the analyzer
// reads them once SkipFallbackCopies has applied.
func WithoutFallbackCopies(repo *Repository) FallbackCandidates {
	return FallbackCandidates{repo}
}

// SkipFallbackCopies makes a list its candidates through
// FallbackCandidates. cmd/silo calls it on the analyzer it builds.
func SkipFallbackCopies(a *Analyzer) {
	if a == nil {
		return
	}
	if _, done := a.repo.(FallbackCandidates); !done {
		a.repo = FallbackCandidates{a.repo}
	}
}

func skipsCandidate(c Candidate) bool { return fallbackroots.SkipsBackgroundReads(c.FilePath) }

func withoutFallbackCopies(candidates []Candidate, err error) ([]Candidate, error) {
	if err != nil {
		return candidates, err
	}
	return slices.DeleteFunc(candidates, skipsCandidate), nil
}

func (r FallbackCandidates) ListEligibleCandidatePage(ctx context.Context, after *episodeCandidateCursor, seasons int) ([]Candidate, *episodeCandidateCursor, error) {
	candidates, next, err := r.introRepository.ListEligibleCandidatePage(ctx, after, seasons)
	candidates, err = withoutFallbackCopies(candidates, err)
	return candidates, next, err
}

func (r FallbackCandidates) ListCandidatesForEpisode(ctx context.Context, episodeID string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListCandidatesForEpisode(ctx, episodeID))
}

func (r FallbackCandidates) ListCandidatesForGroup(ctx context.Context, mediaFolderID int, seasonID, analysisGroupKey string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListCandidatesForGroup(ctx, mediaFolderID, seasonID, analysisGroupKey))
}

// ListChapterSilenceBackfillCandidates leaves the copies out of the silence
// backfill. Its query takes the first limit files, those never attempted
// first, and has no cursor; a copy never gets an attempt, so a copy that
// reached the list (its markers predate the root) would stay at its head.
// A list the copies thinned out is therefore asked again for more files,
// until it holds limit primaries or the query runs out,
// so the copies never starve the primaries behind them. A list with no copy
// is returned as the repository returned it.
func (r FallbackCandidates) ListChapterSilenceBackfillCandidates(ctx context.Context, limit int, cfg Config, node string) ([]Candidate, error) {
	want := limit
	for {
		listed, err := r.introRepository.ListChapterSilenceBackfillCandidates(ctx, want, cfg, node)
		if err != nil || !slices.ContainsFunc(listed, skipsCandidate) {
			return listed, err
		}
		listedCount := len(listed)
		kept := slices.DeleteFunc(listed, skipsCandidate)
		if len(kept) >= limit || listedCount < want {
			return kept[:min(limit, len(kept))], nil
		}
		// The order is stable across calls, so the same copies come first.
		// Doubling bounds the calls by the log of how many copies lead.
		want = max(want*2, listedCount-len(kept)+limit)
	}
}

func (r FallbackCandidates) ListMovieCandidatesForItem(ctx context.Context, contentID string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListMovieCandidatesForItem(ctx, contentID))
}

func (r FallbackCandidates) ListMovieCandidatesForFile(ctx context.Context, fileID int) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListMovieCandidatesForFile(ctx, fileID))
}

// ListMovieCandidates leaves the copies out of the nightly movie pages. The
// pass ends at a page shorter than limit, so a page the copies thinned out
// is filled from the pages after it until it holds limit candidates or the
// list ends; the cursor is the last page's. A page with no copy is returned
// as the repository returned it.
func (r FallbackCandidates) ListMovieCandidates(ctx context.Context, node string, after *movieCandidateCursor, limit int) ([]Candidate, *movieCandidateCursor, error) {
	var kept []Candidate
	for {
		need := limit - len(kept)
		if need <= 0 {
			return kept, after, nil
		}
		page, next, err := r.introRepository.ListMovieCandidates(ctx, node, after, need)
		if err != nil {
			return nil, nil, err
		}
		full := len(page) >= need
		if kept == nil && !slices.ContainsFunc(page, skipsCandidate) {
			return page, next, nil
		}
		kept = append(kept, slices.DeleteFunc(page, skipsCandidate)...)
		if len(kept) >= limit || !full || next == nil {
			return kept, next, nil
		}
		after = next
	}
}
