package intromarkers

import (
	"context"
	"slices"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// bloemFallbackCandidates lists the analyzer's candidates without the files
// under a fallback root (fallbackroots.SkipsBackgroundReads). Intro and
// credits detection fingerprint minutes of a file's audio, and a season
// group fingerprints every episode in it, so a copy that stayed in the lists
// would be read from storage where every read costs, even by a lazy analysis
// that a primary's playback started. With no fallback root every list is the
// repository's own.
type bloemFallbackCandidates struct {
	introRepository
}

// SkipFallbackCopies makes a list its candidates through
// bloemFallbackCandidates. cmd/silo calls it on the analyzer it builds.
func SkipFallbackCopies(a *Analyzer) {
	if a == nil {
		return
	}
	if _, done := a.repo.(bloemFallbackCandidates); !done {
		a.repo = bloemFallbackCandidates{a.repo}
	}
}

func skipsCandidate(c Candidate) bool { return fallbackroots.SkipsBackgroundReads(c.FilePath) }

func withoutFallbackCopies(candidates []Candidate, err error) ([]Candidate, error) {
	if err != nil {
		return candidates, err
	}
	return slices.DeleteFunc(candidates, skipsCandidate), nil
}

func (r bloemFallbackCandidates) ListEligibleCandidatePage(ctx context.Context, after *episodeCandidateCursor, seasons int) ([]Candidate, *episodeCandidateCursor, error) {
	candidates, next, err := r.introRepository.ListEligibleCandidatePage(ctx, after, seasons)
	candidates, err = withoutFallbackCopies(candidates, err)
	return candidates, next, err
}

func (r bloemFallbackCandidates) ListCandidatesForEpisode(ctx context.Context, episodeID string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListCandidatesForEpisode(ctx, episodeID))
}

func (r bloemFallbackCandidates) ListCandidatesForGroup(ctx context.Context, mediaFolderID int, seasonID, analysisGroupKey string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListCandidatesForGroup(ctx, mediaFolderID, seasonID, analysisGroupKey))
}

func (r bloemFallbackCandidates) ListChapterSilenceBackfillCandidates(ctx context.Context, limit int, cfg Config, node string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListChapterSilenceBackfillCandidates(ctx, limit, cfg, node))
}

func (r bloemFallbackCandidates) ListMovieCandidatesForItem(ctx context.Context, contentID string) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListMovieCandidatesForItem(ctx, contentID))
}

func (r bloemFallbackCandidates) ListMovieCandidatesForFile(ctx context.Context, fileID int) ([]Candidate, error) {
	return withoutFallbackCopies(r.introRepository.ListMovieCandidatesForFile(ctx, fileID))
}

// ListMovieCandidates leaves the copies out of the nightly movie pages. The
// pass ends at a page shorter than limit, so a page the copies thinned out
// is filled from the pages after it until it holds limit candidates or the
// list ends; the cursor is the last page's. A page with no copy is returned
// as the repository returned it.
func (r bloemFallbackCandidates) ListMovieCandidates(ctx context.Context, node string, after *movieCandidateCursor, limit int) ([]Candidate, *movieCandidateCursor, error) {
	var kept []Candidate
	for {
		page, next, err := r.introRepository.ListMovieCandidates(ctx, node, after, limit)
		if err != nil {
			return nil, nil, err
		}
		full := len(page) >= limit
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
