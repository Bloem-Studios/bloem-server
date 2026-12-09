package historyimport

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Imports and webhook deliveries match provider IDs that their source chose
// against the whole catalog. A match the target profile may not open (a
// library outside its allowlist or its organization's, a disabled library, a
// title above its maturity limits) must neither receive the profile's watch
// state, favorites, ratings or watchlist entries nor read differently from an
// ID the catalog lacks, or the run summary would tell whether an item exists
// in a library the profile cannot see. Security fix from the 2026-12-09 audit;
// Silo has the same gap for library-limited profiles (upstream candidate).

// ContentAccess reports which of the content IDs a profile may open, by every
// access rule.
type ContentAccess func(ctx context.Context, contentIDs []string) (map[string]bool, error)

// ProfileAccessFunc resolves what a profile may open. A nil ContentAccess
// allows every item.
type ProfileAccessFunc func(ctx context.Context, userID int, profileID string) (ContentAccess, error)

// SetProfileAccess installs how a run learns what its profile may open.
// Without it every catalog item can match.
func (s *Service) SetProfileAccess(resolve ProfileAccessFunc) {
	if s != nil {
		s.profileAccess = resolve
	}
}

// ScopedTo returns a matcher that sees only the catalog items access allows.
// Anything else matches as if it were absent: the same unmatched reasons, and
// a fallback ID can still find an item the profile may open. A nil access
// returns m.
func (m *Matcher) ScopedTo(access ContentAccess) *Matcher {
	if m == nil || access == nil {
		return m
	}
	return &Matcher{repo: newScopedLookup(m.repo, access)}
}

// scopeMatches drops the matches a run's profile may not open. Their records
// match again through a matcher scoped to the profile, so they read exactly as
// IDs the catalog lacks. A record left ambiguous matches again too, since one
// of the duplicates may be an item the profile cannot open.
func (a *runApplier) scopeMatches(ctx context.Context, records []Record, matches []*Match, reasons []string) error {
	s := a.service
	if s.profileAccess == nil {
		return nil
	}
	access, err := s.profileAccess(ctx, a.run.UserID, a.run.ProfileID)
	if err != nil {
		return fmt.Errorf("resolve the profile's access: %w", err)
	}
	if access == nil {
		return nil
	}
	lookup := newScopedLookup(s.matcher.repo, access)
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		if match != nil {
			ids = append(ids, match.MediaItemID)
		}
	}
	open, err := lookup.allowed(ctx, ids)
	if err != nil {
		return err
	}
	scoped := &Matcher{repo: lookup}
	for i, record := range records {
		if match := matches[i]; match != nil && open[match.MediaItemID] {
			continue
		}
		if matches[i] == nil && !strings.Contains(reasons[i], ambiguousReasonPrefix) {
			continue
		}
		match, reason, err := scoped.Match(ctx, record)
		switch {
		case err == nil:
			matches[i], reasons[i] = match, reason
		case matchFailsAgain(err):
			matches[i], reasons[i] = nil, ""
			addRunWarning(a.summary, err.Error())
		default:
			return err
		}
	}
	return nil
}

// scopedLookup is a matcherRepository that hides the rows access does not
// allow. It remembers each answer, so one item is checked once.
type scopedLookup struct {
	inner  matcherRepository
	access ContentAccess
	open   map[string]bool
}

func newScopedLookup(inner matcherRepository, access ContentAccess) *scopedLookup {
	return &scopedLookup{inner: inner, access: access, open: map[string]bool{}}
}

// allowed reports which of ids the profile may open.
func (l *scopedLookup) allowed(ctx context.Context, ids []string) (map[string]bool, error) {
	var unknown []string
	for _, id := range ids {
		if _, ok := l.open[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		got, err := l.access(ctx, unknown)
		if err != nil {
			return nil, fmt.Errorf("check the profile's access: %w", err)
		}
		for _, id := range unknown {
			l.open[id] = got[id]
		}
	}
	return l.open, nil
}

func (l *scopedLookup) keepRows(ctx context.Context, rows []mediaLookupRow, err error) ([]mediaLookupRow, error) {
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ContentID
	}
	open, err := l.allowed(ctx, ids)
	if err != nil {
		return nil, err
	}
	kept := rows[:0:0]
	for _, row := range rows {
		if open[row.ContentID] {
			kept = append(kept, row)
		}
	}
	return kept, nil
}

func (l *scopedLookup) MatchMediaByExternalID(ctx context.Context, kind, column, value string) ([]mediaLookupRow, error) {
	rows, err := l.inner.MatchMediaByExternalID(ctx, kind, column, value)
	return l.keepRows(ctx, rows, err)
}

func (l *scopedLookup) MatchEpisodeByExternalID(ctx context.Context, column, value string) ([]mediaLookupRow, error) {
	rows, err := l.inner.MatchEpisodeByExternalID(ctx, column, value)
	return l.keepRows(ctx, rows, err)
}

func (l *scopedLookup) MatchEpisodeBySeriesExternalID(ctx context.Context, column, value string, seasonNumber, episodeNumber int) ([]mediaLookupRow, error) {
	rows, err := l.inner.MatchEpisodeBySeriesExternalID(ctx, column, value, seasonNumber, episodeNumber)
	return l.keepRows(ctx, rows, err)
}

func (l *scopedLookup) MatchEpisodeBySeries(ctx context.Context, seriesID string, seasonNumber, episodeNumber int) (*Match, error) {
	match, err := l.inner.MatchEpisodeBySeries(ctx, seriesID, seasonNumber, episodeNumber)
	if err != nil || match == nil {
		return match, err
	}
	open, err := l.allowed(ctx, []string{match.MediaItemID})
	if err != nil {
		return nil, err
	}
	if !open[match.MediaItemID] {
		return nil, nil
	}
	return match, nil
}

func (l *scopedLookup) MatchEpisodesBySeries(ctx context.Context, seriesID string, seasonNumber *int, watchedAt *time.Time, allowedLibraryIDs []int) ([]Match, error) {
	matches, err := l.inner.MatchEpisodesBySeries(ctx, seriesID, seasonNumber, watchedAt, allowedLibraryIDs)
	if err != nil || len(matches) == 0 {
		return matches, err
	}
	ids := make([]string, len(matches))
	for i, match := range matches {
		ids[i] = match.MediaItemID
	}
	open, err := l.allowed(ctx, ids)
	if err != nil {
		return nil, err
	}
	kept := matches[:0:0]
	for _, match := range matches {
		if open[match.MediaItemID] {
			kept = append(kept, match)
		}
	}
	return kept, nil
}
