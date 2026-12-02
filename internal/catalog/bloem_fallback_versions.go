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
// fallback copy reads as the item's ordinary version. It keeps the order, does
// not change files, and returns files itself when it drops nothing, which is
// always the case when no fallback registry is installed. It answers from
// memory only.
func HideFallbackVersions(files []*models.MediaFile) []*models.MediaFile {
	return HideFallbackVersionsFor(files, AccessFilter{})
}

// HideFallbackVersionsFor is HideFallbackVersions for one viewer: only a
// primary in a library the viewer may reach (the filter's library allow and
// deny lists, and the presentation library when the read is scoped to it)
// hides the fallback copies, so a viewer who cannot reach the primary's
// library still gets the copy. The playback-quality ceiling is left out on
// purpose: a 4K primary hides its HD copy from a viewer capped below 4K, who
// then gets what an item with only a 4K version gives them, never the copy.
//
// FilterMediaFilesByAccess and ResolveEditionAliases call it, and so do the
// playback handler's alternate versions, the episode list's playability check
// and the download version pick, which read unfiltered sibling lists: no
// version list, default, alias, alternate or download offers a hidden copy
// beside a healthy primary.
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
	if fallback == nil || !hasPlayablePrimary(files, fallback, filter) {
		return files
	}
	kept := make([]*models.MediaFile, 0, len(files))
	for i, file := range files {
		if !fallback[i] {
			kept = append(kept, file)
		}
	}
	return kept
}

// hasPlayablePrimary reports whether a file outside the fallback roots is
// present, in a library the viewer may reach, and not in storage trouble.
func hasPlayablePrimary(files []*models.MediaFile, fallback []bool, filter AccessFilter) bool {
	libraries := filter
	libraries.MaxPlaybackQuality = ""
	scopeLibrary := filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil
	for i, file := range files {
		if file == nil || fallback[i] || file.MissingSince != nil || !FileAllowedByAccess(file, libraries) ||
			(scopeLibrary && file.MediaFolderID != *filter.PresentationLibraryID) {
			continue
		}
		if !storagetrouble.InTrouble(file.ID, file.FilePath) {
			return true
		}
	}
	return false
}
