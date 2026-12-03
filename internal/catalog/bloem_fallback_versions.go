package catalog

import (
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// HideFallbackVersions drops the hidden second copies under a library's
// fallback roots (fallbackroots) from one item's sibling files while the item
// still has a primary copy that is present and whose file and folder are not
// in trouble (storagetrouble). Without such a primary the copies stay, so a
// fallback copy reads as the item's ordinary version. A primary in trouble
// is dropped in turn while a copy that is present and not in trouble stands
// in for it, so the item never shows the primary that cannot play beside its
// copy; when every copy is in trouble or gone, the primary stays, and no
// item loses its last version. It keeps the order, does not change files,
// and returns files itself when it drops nothing, which is always the case
// when no fallback registry is installed. It answers from memory only.
func HideFallbackVersions(files []*models.MediaFile) []*models.MediaFile {
	return HideFallbackVersionsFor(files, AccessFilter{})
}

// HideFallbackVersionsFor is HideFallbackVersions for one viewer: only a
// primary in a library the viewer may reach (the filter's library allow and
// deny lists, and the presentation library when the read is scoped to it)
// hides the fallback copies, and only a copy the viewer may reach that way
// hides a primary in trouble, so a viewer who cannot reach one still gets the
// other. The playback-quality ceiling is left out on purpose: a 4K primary
// hides its HD copy from a viewer capped below 4K, who then gets what an item
// with only a 4K version gives them, never the copy.
//
// FilterMediaFilesByAccess and ResolveEditionAliases call it, and so do the
// playback handler's alternate versions, the episode list's playability check
// and the download version pick, which read unfiltered sibling lists: no
// version list, default, alias, alternate or download offers a hidden copy
// beside a healthy primary, or a primary in trouble beside a healthy copy.
func HideFallbackVersionsFor(files []*models.MediaFile, filter AccessFilter) []*models.MediaFile {
	roots := fallbackroots.Default()
	if roots == nil || len(files) == 0 {
		return files
	}
	var fallback []bool
	for i, file := range files {
		if file != nil && roots.IsFallback(file.FilePath) {
			if fallback == nil {
				fallback = make([]bool, len(files))
			}
			fallback[i] = true
		}
	}
	if fallback == nil {
		return files
	}
	hideCopies := hasHealthySibling(files, fallback, filter, false)
	hideTroubled := hasHealthySibling(files, fallback, filter, true)
	kept := make([]*models.MediaFile, 0, len(files))
	for i, file := range files {
		switch {
		case fallback[i] && hideCopies:
		case !fallback[i] && hideTroubled && file != nil && storagetrouble.InTrouble(file.ID, file.FilePath):
		default:
			kept = append(kept, file)
		}
	}
	if len(kept) == len(files) {
		return files
	}
	return kept
}

// hasHealthySibling reports whether a file that is a fallback copy (wantCopy
// true) or a primary (wantCopy false) is present, in a library the viewer may
// reach, and not in storage trouble.
func hasHealthySibling(files []*models.MediaFile, fallback []bool, filter AccessFilter, wantCopy bool) bool {
	libraries := filter
	libraries.MaxPlaybackQuality = ""
	scopeLibrary := filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil
	for i, file := range files {
		if file == nil || fallback[i] != wantCopy || file.MissingSince != nil || !FileAllowedByAccess(file, libraries) ||
			(scopeLibrary && file.MediaFolderID != *filter.PresentationLibraryID) {
			continue
		}
		if !storagetrouble.InTrouble(file.ID, file.FilePath) {
			return true
		}
	}
	return false
}
