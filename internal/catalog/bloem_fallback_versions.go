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
// copy. A copy in trouble is dropped beside a present primary, so an item
// whose primary and copy are both in trouble shows one version, the primary.
// No item loses its last version, and no part of a multipart item its last
// file. It keeps the order, does not change files, and returns files itself
// when it drops nothing, which is always the case when no fallback registry
// is installed. It answers from memory only.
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
// Files stand in for each other only within one part (sameFallbackPart): a
// part's copy is hidden by a healthy primary of that part, and a part's
// primary in trouble by a copy of that part which is shown. Folder trouble
// counts only in libraries with a fallback root, the only place a copy can
// stand in (fallbackTrouble); fallbackHiddenCondition is the same rule in SQL.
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
	fallback := markFallbackFiles(files, roots)
	if fallback == nil {
		return files
	}
	h := newFallbackHiding(files, fallback, fallbackTrouble(roots), filter)
	kept := make([]*models.MediaFile, 0, len(files))
	for i, file := range files {
		if file != nil && h.hidden(i) {
			continue
		}
		kept = append(kept, file)
	}
	if len(kept) == len(files) {
		return files
	}
	return kept
}

// markFallbackFiles reports which files lie under a fallback root, or nil
// when none does.
func markFallbackFiles(files []*models.MediaFile, roots *fallbackroots.Registry) []bool {
	var fallback []bool
	for i, file := range files {
		if file != nil && roots.IsFallback(file.FilePath) {
			if fallback == nil {
				fallback = make([]bool, len(files))
			}
			fallback[i] = true
		}
	}
	return fallback
}

// fallbackHiding holds one sibling list's facts for HideFallbackVersionsFor:
// which files are copies, in trouble, and present and reachable for the viewer.
type fallbackHiding struct {
	files     []*models.MediaFile
	fallback  []bool
	troubled  []bool
	reachable []bool
}

func newFallbackHiding(files []*models.MediaFile, fallback []bool, inTrouble func(*models.MediaFile) bool, filter AccessFilter) *fallbackHiding {
	h := &fallbackHiding{
		files:     files,
		fallback:  fallback,
		troubled:  make([]bool, len(files)),
		reachable: make([]bool, len(files)),
	}
	libraries := filter
	libraries.MaxPlaybackQuality = ""
	scopeLibrary := filter.ScopeFilesToLibrary && filter.PresentationLibraryID != nil
	for i, file := range files {
		if file == nil {
			continue
		}
		h.troubled[i] = inTrouble(file)
		h.reachable[i] = file.MissingSince == nil && FileAllowedByAccess(file, libraries) &&
			(!scopeLibrary || file.MediaFolderID == *filter.PresentationLibraryID)
	}
	return h
}

// sibling reports whether a file j other than i, present and reachable, of
// i's part, is a copy (or a primary), and healthy when that is asked.
func (h *fallbackHiding) sibling(i int, copies, healthy bool) bool {
	for j, file := range h.files {
		if j != i && file != nil && h.reachable[j] && h.fallback[j] == copies && (!healthy || !h.troubled[j]) &&
			sameFallbackPart(h.files[i], file) {
			return true
		}
	}
	return false
}

// shownCopy reports whether a healthy copy of i's part is kept: no healthy
// primary of its own part hides it.
func (h *fallbackHiding) shownCopy(i int) bool {
	for j, file := range h.files {
		if j != i && file != nil && h.reachable[j] && h.fallback[j] && !h.troubled[j] &&
			sameFallbackPart(h.files[i], file) && !h.sibling(j, false, true) {
			return true
		}
	}
	return false
}

func (h *fallbackHiding) hidden(i int) bool {
	if h.fallback[i] {
		// A healthy primary of its part hides a copy; any present primary of
		// its part hides a copy in trouble.
		return h.sibling(i, false, true) || (h.troubled[i] && h.sibling(i, false, false))
	}
	// A primary in trouble hides behind a copy of its part that is shown, or
	// beside a healthy primary of its part and a healthy copy.
	return h.troubled[i] && (h.shownCopy(i) || (h.sibling(i, false, true) && h.sibling(i, true, true)))
}

// sameFallbackPart reports whether two sibling files can stand in for each
// other: either is a whole presentation (one part), or both are the same part
// of a multipart one. A whole file thus counts for every part, so a healthy
// part of a multipart primary still hides a single-file copy.
func sameFallbackPart(a, b *models.MediaFile) bool {
	return a.PresentationPartTotal <= 1 || b.PresentationPartTotal <= 1 || a.PresentationPartIndex == b.PresentationPartIndex
}

// fallbackTrouble returns the trouble test the hiding rule uses: the file is
// in trouble itself, or lies under a troubled folder of a library that has a
// fallback root. Trouble elsewhere cannot make a copy stand in, and leaving it
// out keeps the SQL condition (bindTroubleCondition) small during a broad
// outage.
func fallbackTrouble(roots *fallbackroots.Registry) func(*models.MediaFile) bool {
	tracker := storagetrouble.Default()
	if tracker == nil {
		return func(*models.MediaFile) bool { return false }
	}
	libraries := fallbackLibraries(roots)
	keep := func(libraryID int) bool { return libraries[libraryID] }
	return func(file *models.MediaFile) bool {
		return tracker.FileInTrouble(file.ID) || tracker.FolderInTroubleAmong(file.FilePath, keep)
	}
}

// fallbackLibraries is the set of libraries with a fallback root.
func fallbackLibraries(roots *fallbackroots.Registry) map[int]bool {
	libraries := make(map[int]bool)
	for _, root := range roots.Roots() {
		libraries[root.LibraryID] = true
	}
	return libraries
}
