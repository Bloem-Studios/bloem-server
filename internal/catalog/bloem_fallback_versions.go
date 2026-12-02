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
// primary the viewer may play (FileAllowedByAccess, and the presentation
// library when the read is scoped to it) hides the fallback copies, so a
// viewer who cannot reach the primary still gets the copy.
//
// FilterMediaFilesByAccess and ResolveEditionAliases call it, so version
// lists, default versions, edition aliases and the playback handler's
// quality and bandwidth alternates never offer a hidden copy beside a
// playable primary.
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
// present, visible to the viewer, and not in storage trouble.
func hasPlayablePrimary(files []*models.MediaFile, fallback []bool, filter AccessFilter) bool {
	scopeLibrary := filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil
	for i, file := range files {
		if file == nil || fallback[i] || file.MissingSince != nil || !FileAllowedByAccess(file, filter) ||
			(scopeLibrary && file.MediaFolderID != *filter.PresentationLibraryID) {
			continue
		}
		if !storagetrouble.InTrouble(file.ID, file.FilePath) {
			return true
		}
	}
	return false
}
