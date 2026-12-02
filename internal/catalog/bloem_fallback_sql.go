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
// the media_files alias: it fails for a file under a fallback root while a
// sibling of the same item is present, outside the fallback roots, not under
// a troubled folder, not a troubled file, and in a library the viewer may
// reach by library access and the read's library scope (never by the
// playback-quality ceiling). Siblings share the episode_id of an episode's
// file, or the content_id of a file with no episode_id (a movie's).
//
// It returns "" and binds nothing when no fallback root is configured, so
// queries stay as Silo writes them. bind records a value and returns its
// placeholder position; it must number consecutively, as every caller's
// does, because one root's range bounds take consecutive placeholders.
//
// The trouble state is a snapshot taken when the query is built, as the Go
// rule reads it when the list is filtered. The fallback root test comes
// first, so a file outside the roots never runs the sibling probe, which
// reads the partial episode_id or content_id index on present files.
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

	sibling := []string{
		"sibling.missing_since IS NULL",
		"sibling.id <> " + alias + ".id",
		"NOT " + inFallback("sibling.file_path"),
	}
	if tracker := storagetrouble.Default(); tracker != nil {
		if troubled := troubledFolderRoots(tracker.Snapshot()); len(troubled) > 0 {
			sibling = append(sibling, "NOT "+rangeCoverageSQL("sibling.file_path", troubled, bindRangeCoverage(troubled, bind)))
		}
		if files := tracker.TroubledFiles(); len(files) > 0 {
			sibling = append(sibling, fmt.Sprintf("NOT (sibling.id = ANY($%d))", bind(files)))
		}
	}
	if filter.AllowedLibraryIDs != nil {
		sibling = append(sibling, fmt.Sprintf("sibling.media_folder_id = ANY($%d)", bind(filter.AllowedLibraryIDs)))
	}
	if len(filter.DisabledLibraryIDs) > 0 {
		sibling = append(sibling, fmt.Sprintf("NOT (sibling.media_folder_id = ANY($%d))", bind(filter.DisabledLibraryIDs)))
	}
	if filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil {
		sibling = append(sibling, fmt.Sprintf("sibling.media_folder_id = $%d", bind(*filter.PresentationLibraryID)))
	}
	where := strings.Join(sibling, " AND ")

	// CASE runs one probe: by episode_id for an episode's file, by
	// content_id for a movie's.
	return fmt.Sprintf(`NOT (%[1]s AND CASE WHEN %[2]s.episode_id IS NOT NULL
		THEN EXISTS (SELECT 1 FROM media_files sibling WHERE sibling.episode_id = %[2]s.episode_id AND %[3]s)
		ELSE EXISTS (SELECT 1 FROM media_files sibling WHERE sibling.content_id = %[2]s.content_id AND sibling.episode_id IS NULL AND %[3]s)
		END)`, inFallback(alias+".file_path"), alias, where)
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
