package storagetrouble

import "sync/atomic"

var defaultTracker atomic.Pointer[Tracker]

// SetDefault installs the process-wide tracker used by the hot-path helpers.
// Passing nil removes it.
func SetDefault(t *Tracker) { defaultTracker.Store(t) }

// Default returns the process-wide tracker, or nil when none is set.
func Default() *Tracker { return defaultTracker.Load() }

// InTrouble reports whether the file, or any troubled folder containing path,
// is in trouble. It is false when no default tracker is set.
func InTrouble(fileID int, path string) bool {
	t := Default()
	if t == nil {
		return false
	}
	if t.FileInTrouble(fileID) {
		return true
	}
	_, ok := t.FolderInTrouble(path)
	return ok
}
