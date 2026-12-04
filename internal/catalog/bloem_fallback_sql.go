package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/pathscope"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// appendFallbackHiddenCondition appends fallbackHiddenCondition to
// conditions when it is not empty. mediaFileAccessConditions calls it, so
// every SQL reader of a viewer's files (overlay badges, Jellyfin
// MediaSourceCount, season availability, source bitrates, the episode
// playability check under a quality ceiling, ...) leaves the hidden copies
// out as FilterMediaFilesByAccess does in Go.
func appendFallbackHiddenCondition(conditions []string, alias string, filter AccessFilter, bind func(any) int) []string {
	if hidden := fallbackHiddenCondition(alias, filter, bind); hidden != "" {
		conditions = append(conditions, hidden)
	}
	return conditions
}

// andFallbackHiddenCondition returns condition joined with
// fallbackHiddenCondition by AND, or condition unchanged when no fallback
// root is configured. It is for readers that number placeholders by hand: it
// appends the values to *args and leaves *argIdx at the next free position.
// The playable target resolver and the recently added TV rows call it only
// inside their quality-ceiling branch, the one place a hidden copy can change
// their answer: there a primary above the ceiling must not let its copy under
// it offer a play target or an arrival, as the version list and episode list
// already leave the copy out. Without a ceiling any copy's primary already
// answers, so those queries stay as Silo writes them.
func andFallbackHiddenCondition(condition, alias string, filter AccessFilter, args *[]any, argIdx *int) string {
	hidden := fallbackHiddenCondition(alias, filter, func(value any) int {
		*args = append(*args, value)
		*argIdx = len(*args) + 1
		return len(*args)
	})
	if hidden == "" {
		return condition
	}
	return condition + " AND " + hidden
}

// fallbackHiddenCondition is HideFallbackVersionsFor as an SQL condition over
// the media_files alias. A sibling counts when it is present, another file of
// the same item and part (sameFallbackPart), and in a library the viewer may
// reach by library access and the read's library scope (never by the
// playback-quality ceiling); it is healthy when neither it nor its folder is
// in trouble. The condition fails for
//
//   - a file under a fallback root beside a healthy sibling outside the roots
//     (a primary), or, when the file is in trouble, beside any primary;
//   - a file outside the roots that is in trouble beside a healthy copy that is
//     shown (no healthy primary of the copy's own part), or beside both a
//     healthy copy and a healthy primary.
//
// Siblings share the episode_id of an episode's file, or the content_id of a
// file with no episode_id (a movie's).
//
// It returns "" and binds nothing when no fallback root is configured, so
// queries stay as Silo writes them. bind records a value and returns its
// placeholder position; it must number consecutively, as every caller's
// does, because one root's range bounds take consecutive placeholders.
//
// The trouble state is a snapshot taken when the query is built, as the Go
// rule reads it when the list is filtered; with nothing in trouble only the
// first test is rendered, and only the troubled folders of libraries with a
// fallback root are bound (bindTroubleCondition). The fallback root test
// comes first, and the trouble test first in the others, so a file outside
// the roots and out of trouble never runs a sibling probe, which reads the
// partial episode_id or content_id index on present files.
//
// The resolution fields denormalised into episode_catalog_entries (and the
// resolution sort over media_files) still see the copies: a copy is capped
// at 1080p and is a second copy of the same title, so it does not raise an
// item's best resolution beside its primary.
func fallbackHiddenCondition(alias string, filter AccessFilter, bind func(any) int) string {
	roots := fallbackroots.Default().Roots()
	if len(roots) == 0 {
		return ""
	}
	paths := make([]string, 0, len(roots))
	for _, root := range roots {
		paths = append(paths, root.Path)
	}
	fallbackAt := bindRangeCoverage(paths, bind)
	inFallback := func(column string) string {
		return rangeCoverageSQL(column, paths, fallbackAt)
	}
	troubled := bindTroubleCondition(roots, bind)
	reach := siblingReachConditions(filter, bind)
	// sibling is an EXISTS probe for a sibling of alias's item, aliased as,
	// of part's part and other than part: a copy or a primary, healthy when
	// asked, passing more.
	sibling := func(as, part string, copies, healthy bool, more ...string) string {
		tests := []string{as + ".missing_since IS NULL", as + ".id <> " + part + ".id"}
		if copies {
			tests = append(tests, inFallback(as+".file_path"))
		} else {
			tests = append(tests, "NOT "+inFallback(as+".file_path"))
		}
		if trouble := troubled(as); healthy && trouble != "" {
			tests = append(tests, "NOT "+trouble)
		}
		tests = append(tests, sameFallbackPartSQL(part, as))
		tests = append(tests, reach(as)...)
		return siblingExistsSQL(alias, as, strings.Join(append(tests, more...), " AND "))
	}

	hidden := "NOT (" + inFallback(alias+".file_path") + " AND " + sibling("sibling", alias, false, true) + ")"
	trouble := troubled(alias)
	if trouble == "" {
		return hidden
	}
	// A copy in trouble beside any primary of its part.
	hidden += " AND NOT (" + inFallback(alias+".file_path") + " AND " + trouble + " AND " + sibling("sibling", alias, false, false) + ")"
	// A primary in trouble beside a healthy copy of its part, when a healthy
	// primary of its part is shown too or such a copy is shown (no healthy
	// primary of the copy's own part hides it). The plain copy probe comes
	// first, so a primary without a copy, the common case in an outage, runs
	// one probe.
	shownCopy := sibling("sibling", alias, true, true, "NOT "+sibling("shown", "sibling", false, true))
	hidden += " AND NOT (" + trouble + " AND NOT " + inFallback(alias+".file_path") + " AND " + sibling("sibling", alias, true, true) +
		" AND (" + sibling("sibling", alias, false, true) + " OR " + shownCopy + "))"
	return hidden
}

// sameFallbackPartSQL is sameFallbackPart over two media_files aliases.
func sameFallbackPartSQL(a, b string) string {
	return fmt.Sprintf("(COALESCE(%[1]s.presentation_part_total, 0) <= 1 OR COALESCE(%[2]s.presentation_part_total, 0) <= 1 OR "+
		"COALESCE(%[1]s.presentation_part_index, 0) = COALESCE(%[2]s.presentation_part_index, 0))", a, b)
}

// bindTroubleCondition binds the troubled files and the troubled folders of
// the libraries with a fallback root (fallbackTrouble) and returns the
// condition that a media_files alias is in trouble, "" when nothing is. A
// broad outage can put hundreds of roots in trouble; only those of the few
// libraries with a fallback root can change what a reader sees.
func bindTroubleCondition(roots []fallbackroots.Root, bind func(any) int) func(alias string) string {
	tracker := storagetrouble.Default()
	if tracker == nil {
		return func(string) string { return "" }
	}
	libraries := make(map[int]bool, len(roots))
	for _, root := range roots {
		libraries[root.LibraryID] = true
	}
	var entries []storagetrouble.Entry
	for _, entry := range tracker.Snapshot() {
		if libraries[entry.LibraryID] {
			entries = append(entries, entry)
		}
	}
	folders, files := troubledFolderRoots(entries), tracker.TroubledFiles()
	var foldersAt, filesAt int
	if len(folders) > 0 {
		foldersAt = bindRangeCoverage(folders, bind)
	}
	if len(files) > 0 {
		filesAt = bind(files)
	}
	return func(alias string) string {
		var tests []string
		if len(folders) > 0 {
			tests = append(tests, rangeCoverageSQL(alias+".file_path", folders, foldersAt))
		}
		if len(files) > 0 {
			tests = append(tests, fmt.Sprintf("%s.id = ANY($%d)", alias, filesAt))
		}
		if len(tests) == 0 {
			return ""
		}
		return "(" + strings.Join(tests, " OR ") + ")"
	}
}

// siblingReachConditions binds the library tests a sibling must pass to
// count, and returns them for a sibling alias: the filter's library allow and
// deny lists, and the presentation library when the read is scoped to it.
func siblingReachConditions(filter AccessFilter, bind func(any) int) func(as string) []string {
	var formats []string
	if filter.AllowedLibraryIDs != nil {
		formats = append(formats, fmt.Sprintf("%%[1]s.media_folder_id = ANY($%d)", bind(filter.AllowedLibraryIDs)))
	}
	if len(filter.DisabledLibraryIDs) > 0 {
		formats = append(formats, fmt.Sprintf("NOT (%%[1]s.media_folder_id = ANY($%d))", bind(filter.DisabledLibraryIDs)))
	}
	if filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil {
		formats = append(formats, fmt.Sprintf("%%[1]s.media_folder_id = $%d", bind(*filter.PresentationLibraryID)))
	}
	return func(as string) []string {
		reach := make([]string, 0, len(formats))
		for _, format := range formats {
			reach = append(reach, fmt.Sprintf(format, as))
		}
		return reach
	}
}

// siblingExistsSQL runs one probe, aliased as, for a sibling of item's row
// passing where: by episode_id (or a multi-episode file spanning that episode)
// for an episode's file, by content_id for a movie's.
func siblingExistsSQL(item, as, where string) string {
	cov, first := as+"_cov", as+"_first"
	return fmt.Sprintf(`CASE WHEN %[1]s.episode_id IS NOT NULL
		THEN (EXISTS (SELECT 1 FROM media_files %[2]s WHERE %[2]s.episode_id = %[1]s.episode_id AND %[3]s)
			OR EXISTS (SELECT 1
				FROM episodes %[4]s
				JOIN episodes %[5]s ON %[5]s.series_id = %[4]s.series_id
				     AND %[6]s = %[7]s
				     AND %[8]s BETWEEN %[9]s - %[10]d AND %[9]s - 1
				JOIN media_files %[2]s ON %[2]s.episode_id = %[5]s.content_id
				     AND %[2]s.multi_episode_end > %[2]s.multi_episode_start
				     AND %[9]s BETWEEN %[2]s.multi_episode_start AND %[2]s.multi_episode_end
				WHERE %[4]s.content_id = %[1]s.episode_id
				  AND %[3]s))
		ELSE EXISTS (SELECT 1 FROM media_files %[2]s WHERE %[2]s.content_id = %[1]s.content_id AND %[2]s.episode_id IS NULL AND %[3]s)
		END`, item, as, where, cov, first,
		EpisodeFileSeasonSQL(first), EpisodeFileSeasonSQL(cov),
		EpisodeFileEpisodeSQL(first), EpisodeFileEpisodeSQL(cov),
		MaxEpisodeSpan)
}

// bindRangeCoverage binds the values pathscope.RangeCoverageClauses takes for
// roots and returns the first one's placeholder position.
func bindRangeCoverage(roots []string, bind func(any) int) int {
	_, args := pathscope.RangeCoverageClauses("", roots, 1)
	first := 0
	for i, arg := range args {
		if at := bind(arg); i == 0 {
			first = at
		}
	}
	return first
}

// rangeCoverageSQL is the parenthesised OR of pathscope.RangeCoverageClauses
// over column, its values bound from position first.
func rangeCoverageSQL(column string, roots []string, first int) string {
	clauses, _ := pathscope.RangeCoverageClauses(column, roots, first)
	return "(" + strings.Join(clauses, " OR ") + ")"
}

// troubledFolderRoots returns the distinct roots of the troubled folders, as
// storagetrouble.Tracker.FolderInTrouble matches them: without trailing
// separators, the filesystem root as "/".
func troubledFolderRoots(entries []storagetrouble.Entry) []string {
	roots := make([]string, 0, len(entries))
	for _, entry := range entries {
		root := strings.TrimRight(entry.Root, "/")
		if root == "" {
			root = "/"
		}
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}
