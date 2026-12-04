// Package storagetrouble learns that a library's storage is failing from real
// playback failures, never from background probing of healthy storage. Once a
// library root is marked as troubled, hot-path lookups short-circuit requests
// under it, and only the troubled roots are re-probed on an interval until
// they recover. With nothing in trouble the tracker performs no I/O at all.
package storagetrouble

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

const (
	// DefaultInterval is how often troubled folders are re-probed.
	DefaultInterval = 20 * time.Second

	fileFailureWindow = 2 * time.Minute
	fileFailureCount  = 2
	fileTroubleTTL    = 10 * time.Minute
)

// Folder identifies a library root.
type Folder struct {
	LibraryID int
	Root      string
}

// Entry describes a folder currently in trouble.
type Entry struct {
	Root      string
	LibraryID int
	Reason    string
	Since     time.Time
	LastCheck time.Time
}

// Options configures a Tracker. Zero values select defaults.
type Options struct {
	// Interval between probe rounds. Default 20s.
	Interval time.Duration
	// Probe checks one root. Default rootcheck.ProbeWithTimeout with
	// rootcheck.DefaultProbeTimeout.
	Probe func(ctx context.Context, root string) rootcheck.Result
	// OnRecovered is called (outside locks) after a folder recovers, with
	// the entry it had (its Reason and Since), to decide on a scan.
	OnRecovered func(e Entry)
	// OnChange is called (outside locks) when a folder enters or leaves trouble.
	OnChange func(e Entry, inTrouble bool)
	// Now returns the current time. Default time.Now.
	Now func() time.Time
}

type folderState struct {
	entry Entry
	match string // Root with trailing separators trimmed, for prefix matching
}

type fileState struct {
	failures     []time.Time
	troubleUntil time.Time
}

// Tracker records troubled folders and files. It is safe for concurrent use.
type Tracker struct {
	opts Options

	mu      sync.RWMutex
	folders map[Folder]*folderState
	files   map[int]*fileState
}

// New returns a Tracker with defaults applied.
func New(opts Options) *Tracker {
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.Probe == nil {
		opts.Probe = func(ctx context.Context, root string) rootcheck.Result {
			return rootcheck.ProbeWithTimeout(ctx, root, rootcheck.DefaultProbeTimeout)
		}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Tracker{
		opts:    opts,
		folders: make(map[Folder]*folderState),
		files:   make(map[int]*fileState),
	}
}

// Run re-probes troubled folders every Interval until ctx is done. A round
// with no troubled folders does no I/O. Each folder gets at most one probe per
// round, and a round finishes before the next one starts.
func (t *Tracker) Run(ctx context.Context) {
	ticker := time.NewTicker(t.opts.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t.probeRound(ctx)
		}
	}
}

func (t *Tracker) probeRound(ctx context.Context) {
	now := t.opts.Now()
	t.mu.Lock()
	for id, st := range t.files {
		if t.fileExpired(st, now) {
			delete(t.files, id)
		}
	}
	folders := make([]Folder, 0, len(t.folders))
	for f := range t.folders {
		folders = append(folders, f)
	}
	t.mu.Unlock()
	if len(folders) == 0 {
		return
	}

	var wg sync.WaitGroup
	for _, f := range folders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.probeFolder(ctx, f)
		}()
	}
	wg.Wait()
}

func (t *Tracker) probeFolder(ctx context.Context, f Folder) {
	res := t.opts.Probe(ctx, f.Root)
	now := t.opts.Now()
	healthy := res.Reachable && !res.Empty

	t.mu.Lock()
	st, ok := t.folders[f]
	if !ok {
		t.mu.Unlock()
		return
	}
	st.entry.LastCheck = now
	if !healthy {
		if res.Empty {
			st.entry.Reason = "empty_root"
		} else if res.ErrorCode != "" && res.ErrorCode != rootcheck.ErrCodeTimeout &&
			st.entry.Reason != "empty_root" && st.entry.Reason != "not_found" {
			// Never downgrade a missing/empty-root reason to a generic errno
			// so recovery still knows a rescan is needed.
			st.entry.Reason = res.ErrorCode
		}
		t.mu.Unlock()
		return
	}
	delete(t.folders, f)
	entry := st.entry
	t.mu.Unlock()

	if t.opts.OnChange != nil {
		t.opts.OnChange(entry, false)
	}
	if t.opts.OnRecovered != nil {
		t.opts.OnRecovered(entry)
	}
}

// MarkFolder records f as in trouble. It is idempotent: marking a folder that
// is already troubled changes nothing. A root that is empty, relative or the
// filesystem root is refused, as it would put every path in trouble.
func (t *Tracker) MarkFolder(f Folder, reason string) {
	if !Markable(f.Root) {
		return
	}
	now := t.opts.Now()
	t.mu.Lock()
	if _, ok := t.folders[f]; ok {
		t.mu.Unlock()
		return
	}
	st := &folderState{
		entry: Entry{Root: f.Root, LibraryID: f.LibraryID, Reason: reason, Since: now},
		match: strings.TrimRight(f.Root, "/"),
	}
	t.folders[f] = st
	entry := st.entry
	t.mu.Unlock()

	if t.opts.OnChange != nil {
		t.opts.OnChange(entry, true)
	}
}

// Markable reports whether root may be marked: an absolute path other than
// the filesystem root.
func Markable(root string) bool {
	return filepath.IsAbs(root) && strings.TrimRight(root, "/") != ""
}

// FolderInTrouble reports whether path is a troubled root or lies beneath one.
// It only consults in-memory state and is O(number of troubled folders).
func (t *Tracker) FolderInTrouble(path string) (Entry, bool) {
	return t.folderInTrouble(path, nil)
}

// FolderInTroubleAmong is FolderInTrouble over the troubled folders of the
// libraries keep accepts only.
func (t *Tracker) FolderInTroubleAmong(path string, keep func(libraryID int) bool) bool {
	_, ok := t.folderInTrouble(path, keep)
	return ok
}

func (t *Tracker) folderInTrouble(path string, keep func(libraryID int) bool) (Entry, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.folders) == 0 {
		return Entry{}, false
	}
	var best *folderState
	for _, st := range t.folders {
		if !under(path, st.match) || (keep != nil && !keep(st.entry.LibraryID)) {
			continue
		}
		// Prefer the most specific (longest) root, then lowest library ID,
		// so the result is deterministic.
		if best == nil || len(st.match) > len(best.match) ||
			(len(st.match) == len(best.match) && st.entry.LibraryID < best.entry.LibraryID) {
			best = st
		}
	}
	if best == nil {
		return Entry{}, false
	}
	return best.entry, true
}

// under reports whether path equals root or is a descendant of it, matching
// only on separator boundaries. root has no trailing slash ("" means "/").
func under(path, root string) bool {
	if root == "" {
		return strings.HasPrefix(path, "/")
	}
	if !strings.HasPrefix(path, root) {
		return false
	}
	return len(path) == len(root) || path[len(root)] == '/'
}

// RecordFileFailure notes a playback failure for a file. Two failures within
// two minutes put the file in trouble for ten minutes.
func (t *Tracker) RecordFileFailure(fileID int, path string) {
	_ = path
	now := t.opts.Now()
	t.mu.Lock()
	defer t.mu.Unlock()

	// Drop expired state so the map cannot grow without bound.
	for id, st := range t.files {
		if id != fileID && t.fileExpired(st, now) {
			delete(t.files, id)
		}
	}

	st := t.files[fileID]
	if st == nil {
		st = &fileState{}
		t.files[fileID] = st
	}
	kept := st.failures[:0]
	for _, at := range st.failures {
		if now.Sub(at) <= fileFailureWindow {
			kept = append(kept, at)
		}
	}
	st.failures = append(kept, now)
	if len(st.failures) >= fileFailureCount {
		st.troubleUntil = now.Add(fileTroubleTTL)
		st.failures = st.failures[:0]
	}
}

func (t *Tracker) fileExpired(st *fileState, now time.Time) bool {
	if now.Before(st.troubleUntil) {
		return false
	}
	for _, at := range st.failures {
		if now.Sub(at) <= fileFailureWindow {
			return false
		}
	}
	return true
}

// FileInTrouble reports whether fileID is currently marked in trouble.
func (t *Tracker) FileInTrouble(fileID int) bool {
	now := t.opts.Now()
	t.mu.RLock()
	defer t.mu.RUnlock()
	st := t.files[fileID]
	return st != nil && now.Before(st.troubleUntil)
}

// TroubledFiles returns the IDs of the files FileInTrouble reports, in
// ascending order, for readers that apply the check in SQL. It is empty, and
// allocates nothing, when no file is in trouble.
func (t *Tracker) TroubledFiles() []int {
	now := t.opts.Now()
	t.mu.RLock()
	var out []int
	for id, st := range t.files {
		if now.Before(st.troubleUntil) {
			out = append(out, id)
		}
	}
	t.mu.RUnlock()
	sort.Ints(out)
	return out
}

// Snapshot returns the troubled folders sorted by Root (then LibraryID).
func (t *Tracker) Snapshot() []Entry {
	t.mu.RLock()
	out := make([]Entry, 0, len(t.folders))
	for _, st := range t.folders {
		out = append(out, st.entry)
	}
	t.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Root != out[j].Root {
			return out[i].Root < out[j].Root
		}
		return out[i].LibraryID < out[j].LibraryID
	})
	return out
}
