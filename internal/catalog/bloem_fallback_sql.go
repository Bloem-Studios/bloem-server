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
// the media_files alias. It fails for a file under a fallback root while a
// sibling of the same item is present, outside the fallback roots, not under
// a troubled folder, not a troubled file, and in a library the viewer may
// reach by library access and the read's library scope (never by the
// playback-quality ceiling). It also fails for a file outside the fallback
// roots that is in trouble (its folder or itself) while a sibling under a
// fallback root passes the same tests: the copy stands in for the primary
// that cannot play. Siblings share the episode_id of an episode's file, or
// the content_id of a file with no episode_id (a movie's).
//
// It returns "" and binds nothing when no fallback root is configured, so
// queries stay as Silo writes them. bind records a value and returns its
// placeholder position; it must number consecutively, as every caller's
// does, because one root's range bounds take consecutive placeholders.
//
// The trouble state is a snapshot taken when the query is built, as the Go
// rule reads it when the list is filtered; with nothing in trouble only the
// first test is rendered. The fallback root test comes first, and the
// trouble test first in the second, so a file outside the roots and out of
// trouble never runs a sibling probe, which reads the partial episode_id or
// content_id index on present files.
//
// The resolution fields denormalised into episode_catalog_entries (and the
// resolution sort over media_files) still see the copies: a copy is capped
// at 1080p and is a second copy of the same title, so it does not raise an
// item's best resolution beside its primary.
func fallbackHiddenCondition(alias string, filter AccessFilter, bind func(any) int) string {
	var roots []string
	for _, root := range fallbackroots.Default().Roots() {
		roots = append(roots, root.Path)
	}
	if len(roots) == 0 {
		return ""
	}
	fallbackAt := bindRangeCoverage(roots, bind)
	inFallback := func(column string) string {
		return rangeCoverageSQL(column, roots, fallbackAt)
	}
	troubled := bindTroubleCondition(bind)
	reach := siblingReachConditions(filter, bind)
	healthy := func(copies bool) string {
		sibling := []string{"sibling.missing_since IS NULL", "sibling.id <> " + alias + ".id"}
		if copies {
			sibling = append(sibling, inFallback("sibling.file_path"))
		} else {
			sibling = append(sibling, "NOT "+inFallback("sibling.file_path"))
		}
		if trouble := troubled("sibling"); trouble != "" {
			sibling = append(sibling, "NOT "+trouble)
		}
		return siblingExistsSQL(alias, strings.Join(append(sibling, reach...), " AND "))
	}

	hidden := "NOT (" + inFallback(alias+".file_path") + " AND " + healthy(false) + ")"
	if trouble := troubled(alias); trouble != "" {
		hidden += " AND NOT (" + trouble + " AND NOT " + inFallback(alias+".file_path") + " AND " + healthy(true) + ")"
	}
	return hidden
}

// bindTroubleCondition binds the troubled folders and files of the storage
// trouble tracker and returns the condition that a media_files alias is in
// trouble, "" when nothing is.
func bindTroubleCondition(bind func(any) int) func(alias string) string {
	tracker := storagetrouble.Default()
	if tracker == nil {
		return func(string) string { return "" }
	}
	folders, files := troubledFolderRoots(tracker.Snapshot()), tracker.TroubledFiles()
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

// siblingReachConditions are the library tests a sibling must pass to count:
// the filter's library allow and deny lists, and the presentation library
// when the read is scoped to it.
func siblingReachConditions(filter AccessFilter, bind func(any) int) []string {
	var reach []string
	if filter.AllowedLibraryIDs != nil {
		reach = append(reach, fmt.Sprintf("sibling.media_folder_id = ANY($%d)", bind(filter.AllowedLibraryIDs)))
	}
	if len(filter.DisabledLibraryIDs) > 0 {
		reach = append(reach, fmt.Sprintf("NOT (sibling.media_folder_id = ANY($%d))", bind(filter.DisabledLibraryIDs)))
	}
	if filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil {
		reach = append(reach, fmt.Sprintf("sibling.media_folder_id = $%d", bind(*filter.PresentationLibraryID)))
	}
	return reach
}

// siblingExistsSQL runs one probe for a sibling of alias passing where: by
// episode_id for an episode's file, by content_id for a movie's.
func siblingExistsSQL(alias, where string) string {
	return fmt.Sprintf(`CASE WHEN %[1]s.episode_id IS NOT NULL
		THEN EXISTS (SELECT 1 FROM media_files sibling WHERE sibling.episode_id = %[1]s.episode_id AND %[2]s)
		ELSE EXISTS (SELECT 1 FROM media_files sibling WHERE sibling.content_id = %[1]s.content_id AND sibling.episode_id IS NULL AND %[2]s)
		END`, alias, where)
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
