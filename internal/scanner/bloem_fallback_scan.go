package scanner

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

// A fallback root's storage can hang instead of failing: a WebDAV or FUSE
// mount whose server is gone answers each lookup after seconds, or never.
// A scan that walked such a root file by file would stall in proportion to
// its size, so a scan treats a fallback root whose storage does not answer
// (fallbackroots.Reachable) as an unreachable root for this scan: it is not
// walked, nothing under it is marked missing, and it is logged once. A root
// that is a folder of links into such a mount stats fine while every link
// hangs, so each lookup a walk makes under a fallback root is bounded too
// (fallbackroots.Lookup), and the first one that hangs or fails with a
// storage error ends the root's walk the same way. With no fallback root
// registered, every function here is the Silo call it wraps.

// The lookups a fallback walk and a fallback file's scan make; tests swap
// them for lookups that hang. Each is read before its lookup's goroutine
// starts, so a swap never races a lookup still blocked.
var (
	defaultFallbackEvalSymlinks = fspath.EvalSymlinks
	defaultFallbackStat         = fspath.Stat
	bloemFallbackEvalSymlinks   = defaultFallbackEvalSymlinks
	bloemFallbackStat           = defaultFallbackStat
	bloemFallbackLstat          = fspath.Lstat
	bloemFallbackReadDir        = fspath.ReadDir
)

// fallbackRootOf returns the registered fallback root path is or lies under.
func fallbackRootOf(path string) (string, bool) {
	return fallbackroots.Default().RootOf(path)
}

// bloemProbeRoots is rootcheck.ProbeManyWithTimeout, except that a fallback
// root whose storage does not answer is unreachable without being probed.
func bloemProbeRoots(ctx context.Context, roots []string, timeout time.Duration) []rootcheck.Result {
	if len(fallbackroots.Default().Roots()) == 0 {
		return rootcheck.ProbeManyWithTimeout(ctx, roots, timeout)
	}
	results := make([]rootcheck.Result, len(roots))
	probe := make([]string, 0, len(roots))
	probed := make([]int, 0, len(roots))
	for i, root := range roots {
		if fallback, ok := fallbackRootOf(root); ok && !fallbackroots.Reachable(ctx, fallback) {
			results[i] = rootcheck.Result{
				ErrorCode:    rootcheck.ErrCodeTimeout,
				ErrorMessage: "Fallback root storage is not answering; skipped for this scan",
			}
			continue
		}
		probe = append(probe, root)
		probed = append(probed, i)
	}
	for j, result := range rootcheck.ProbeManyWithTimeout(ctx, probe, timeout) {
		results[probed[j]] = result
	}
	return results
}

// bloemProbeRoot is bloemProbeRoots for one root.
func bloemProbeRoot(ctx context.Context, root string, timeout time.Duration) rootcheck.Result {
	if _, ok := fallbackRootOf(root); !ok {
		return rootcheck.ProbeWithTimeout(ctx, root, timeout)
	}
	return bloemProbeRoots(ctx, []string{root}, timeout)[0]
}

// fallbackWalk is the fallback root a walk is under, carried in the walk's
// context so the walk's lookups are bounded, and the cancel that ends the
// walk when one of them finds the storage not answering.
type fallbackWalk struct {
	root string
	stop context.CancelCauseFunc
}

type fallbackWalkKey struct{}

// bloemWalkRoot walks a walk root when it lies under a registered fallback
// root, reporting handled=false for every other root so Silo's parallel walk
// runs untouched. A fallback root whose storage does not answer is not walked;
// a walk whose lookups find it not answering is ended there, and what it
// listed under walkRoot is dropped. Either way walkRoot becomes a walk
// failure, so nothing under it is reconciled, and the skip is logged once.
func bloemWalkRoot(
	ctx context.Context,
	walkRoot string,
	mode walkMode,
	visitedPhysicalDirs map[string]struct{},
	rules []ignoreRules,
	filePaths *[]string,
	walkFailures *[]string,
	sidecars *walkSidecars,
) (bool, error) {
	root, ok := fallbackRootOf(walkRoot)
	if !ok {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !fallbackroots.Reachable(ctx, root) {
		if err := ctx.Err(); err != nil {
			return true, err
		}
		slog.WarnContext(ctx, "scanner: fallback root storage is not answering; skipping it for this scan", "component", "scanner",
			"root", root, "scope", walkRoot)
		recordWalkFailure(walkFailures, walkRoot)
		return true, nil
	}
	files, failures := len(*filePaths), len(*walkFailures)
	walkCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	walkCtx = context.WithValue(walkCtx, fallbackWalkKey{}, &fallbackWalk{root: root, stop: stop})
	readDirFn := bloemFallbackReadDir
	readDir := func(path string) ([]os.DirEntry, error) {
		return fallbackWalkLookup(walkCtx, func() ([]os.DirEntry, error) { return readDirFn(path) })
	}
	// Isolate visitedPhysicalDirs and sidecars for the fallback walk so an
	// ErrUnreachable abort leaves neither polluted with partial walk state.
	rootVisited := make(map[string]struct{}, len(visitedPhysicalDirs))
	for k := range visitedPhysicalDirs {
		rootVisited[k] = struct{}{}
	}
	var rootSidecars *walkSidecars
	if sidecars != nil {
		rootSidecars = newWalkSidecars()
	}
	walker := &bloemFallbackWalker{
		mode:                mode,
		visitedPhysicalDirs: rootVisited,
		filePaths:           filePaths,
		walkFailures:        walkFailures,
		sidecars:            rootSidecars,
		readDir:             readDir,
	}
	err := walker.walk(walkCtx, walkRoot, walkRoot, rules)
	if cause := context.Cause(walkCtx); ctx.Err() == nil && errors.Is(cause, fallbackroots.ErrUnreachable) {
		slog.WarnContext(ctx, "scanner: fallback root storage stopped answering; skipping it for this scan", "component", "scanner",
			"root", root, "scope", walkRoot, "error", cause)
		*filePaths = (*filePaths)[:files]
		*walkFailures = (*walkFailures)[:failures]
		recordWalkFailure(walkFailures, walkRoot)
		return true, nil
	}
	for k := range rootVisited {
		visitedPhysicalDirs[k] = struct{}{}
	}
	if sidecars != nil && rootSidecars != nil {
		sidecars.metadata.merge(rootSidecars.metadata)
		maps.Copy(sidecars.trickplay, rootSidecars.trickplay)
	}
	return true, err
}

type bloemFallbackWalker struct {
	mode                walkMode
	visitedPhysicalDirs map[string]struct{}
	filePaths           *[]string
	walkFailures        *[]string
	sidecars            *walkSidecars
	readDir             func(string) ([]os.DirEntry, error)
}

func (w *bloemFallbackWalker) collectFile(ctx context.Context, logicalPath string) {
	if w.mode == walkModeMovie && shouldSkipMovieSupplementalFile(logicalPath) {
		return
	}
	w.mode.collectWalkFile(ctx, logicalPath, w.filePaths)
}

func (w *bloemFallbackWalker) walk(
	ctx context.Context,
	logicalPath string,
	physicalPath string,
	ignoreRulesStack []ignoreRules,
) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}

	info, err := bloemWalkLstat(ctx, physicalPath)
	if err != nil {
		slog.WarnContext(ctx, "scanner: walk lstat failed", "component", "scanner", "path", logicalPath, "physical_path", physicalPath, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return w.walkSymlinkPath(ctx, logicalPath, physicalPath, ignoreRulesStack)
	}
	if !info.IsDir() {
		w.collectFile(ctx, logicalPath)
		return nil
	}
	return w.walkDir(ctx, logicalPath, physicalPath, ignoreRulesStack)
}

func (w *bloemFallbackWalker) walkSymlinkPath(
	ctx context.Context,
	logicalPath string,
	physicalPath string,
	ignoreRulesStack []ignoreRules,
) error {
	resolved, err := bloemWalkEvalSymlinks(ctx, physicalPath)
	if err != nil {
		slog.WarnContext(ctx, "scanner: symlink resolve failed", "component", "scanner", "path", logicalPath, "physical_path", physicalPath, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	targetInfo, err := bloemWalkStat(ctx, resolved)
	if err != nil {
		slog.WarnContext(ctx, "scanner: symlink stat failed", "component", "scanner", "path", logicalPath, "resolved_path", resolved, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	if targetInfo.IsDir() {
		return w.walk(ctx, logicalPath, resolved, ignoreRulesStack)
	}
	w.collectFile(ctx, logicalPath)
	return nil
}

func (w *bloemFallbackWalker) walkDir(
	ctx context.Context,
	logicalPath string,
	physicalPath string,
	ignoreRulesStack []ignoreRules,
) error {
	if w.mode == walkModeMovie && shouldSkipMovieSupplementalDir(logicalPath) {
		return nil
	}
	canonicalDir, err := bloemWalkCanonicalPath(ctx, physicalPath)
	if err != nil {
		slog.WarnContext(ctx, "scanner: canonical path resolution failed", "component", "scanner", "path", logicalPath, "physical_path", physicalPath, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	if _, seen := w.visitedPhysicalDirs[canonicalDir]; seen {
		return nil
	}
	w.visitedPhysicalDirs[canonicalDir] = struct{}{}

	entries, err := readDirectoryWithRetry(ctx, canonicalDir, w.readDir)
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		slog.WarnContext(ctx, "scanner: directory read failed", "component", "scanner", "path", logicalPath, "physical_path", canonicalDir, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	if w.sidecars != nil {
		w.sidecars.record(logicalPath, entries)
	}
	childRules, skip, err := dirIgnoreRules(ignoreRulesStack, logicalPath, canonicalDir, entries)
	if err != nil {
		slog.WarnContext(ctx, "scanner: ignore file read failed", "component", "scanner", "path", logicalPath, "physical_path", canonicalDir, "error", err)
		recordWalkFailure(w.walkFailures, logicalPath)
		return nil
	}
	if skip {
		return nil
	}

	for _, entry := range entries {
		if err := w.walkEntry(ctx, entry, logicalPath, canonicalDir, childRules); err != nil {
			return err
		}
	}
	return nil
}

func (w *bloemFallbackWalker) walkEntry(
	ctx context.Context,
	entry os.DirEntry,
	logicalPath string,
	canonicalDir string,
	childRules []ignoreRules,
) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	logicalChild := filepath.Join(logicalPath, entry.Name())
	physicalChild := filepath.Join(canonicalDir, entry.Name())
	if ignoreRulesMatch(childRules, logicalChild, entry.IsDir()) {
		return nil
	}
	if entry.Type()&os.ModeSymlink != 0 {
		return w.walkSymlinkEntry(ctx, entry.Name(), logicalChild, physicalChild, childRules)
	}
	if entry.IsDir() {
		if SkippedDirName(entry.Name()) {
			return nil
		}
		return w.walk(ctx, logicalChild, physicalChild, childRules)
	}
	w.collectFile(ctx, logicalChild)
	return nil
}

func (w *bloemFallbackWalker) walkSymlinkEntry(
	ctx context.Context,
	name string,
	logicalChild string,
	physicalChild string,
	childRules []ignoreRules,
) error {
	resolved, err := bloemWalkEvalSymlinks(ctx, physicalChild)
	if err != nil {
		slog.WarnContext(ctx, "scanner: symlink resolve failed", "component", "scanner", "path", logicalChild, "physical_path", physicalChild, "error", err)
		recordWalkFailure(w.walkFailures, logicalChild)
		return nil
	}
	targetInfo, err := bloemWalkStat(ctx, resolved)
	if err != nil {
		slog.WarnContext(ctx, "scanner: symlink stat failed", "component", "scanner", "path", logicalChild, "resolved_path", resolved, "error", err)
		recordWalkFailure(w.walkFailures, logicalChild)
		return nil
	}
	if targetInfo.IsDir() {
		if SkippedDirName(name) || ignoreRulesMatch(childRules, logicalChild, true) {
			return nil
		}
		return w.walk(ctx, logicalChild, resolved, childRules)
	}
	w.collectFile(ctx, logicalChild)
	return nil
}

// bloemFallbackScopeUnreachable reports whether path lies under a fallback root
// whose storage is not answering, before unguarded ignore-file or stat checks
// touch it.
func bloemFallbackScopeUnreachable(ctx context.Context, path string) bool {
	root, ok := fallbackRootOf(path)
	if !ok {
		return false
	}
	return !fallbackroots.Reachable(ctx, root)
}

// bloemWalkCanonicalPath is canonicalWalkPath with symlink evaluation bounded
// inside a fallback root's walk.
func bloemWalkCanonicalPath(ctx context.Context, path string) (string, error) {
	if ctx != nil {
		if _, ok := ctx.Value(fallbackWalkKey{}).(*fallbackWalk); ok {
			resolved, err := bloemWalkEvalSymlinks(ctx, path)
			if err != nil {
				return "", err
			}
			return resolved, nil
		}
	}
	return canonicalWalkPath(path)
}

// fallbackWalkLookup runs lookup bounded when ctx is a fallback root's walk,
// ending the walk when the storage does not answer; otherwise it runs it.
func fallbackWalkLookup[T any](ctx context.Context, lookup func() (T, error)) (T, error) {
	var w *fallbackWalk
	if ctx != nil {
		w, _ = ctx.Value(fallbackWalkKey{}).(*fallbackWalk)
	}
	if w == nil {
		return lookup()
	}
	v, err := fallbackroots.Lookup(ctx, w.root, lookup)
	if errors.Is(err, fallbackroots.ErrUnreachable) {
		w.stop(err)
	}
	return v, err
}

// bloemWalkEvalSymlinks is the walk's fspath.EvalSymlinks of a link.
func bloemWalkEvalSymlinks(ctx context.Context, path string) (string, error) {
	evalSymlinks := bloemFallbackEvalSymlinks
	return fallbackWalkLookup(ctx, func() (string, error) { return evalSymlinks(path) })
}

// bloemWalkLstat is the walk's fspath.Lstat of an entry.
func bloemWalkLstat(ctx context.Context, path string) (os.FileInfo, error) {
	lstat := bloemFallbackLstat
	return fallbackWalkLookup(ctx, func() (os.FileInfo, error) { return lstat(path) })
}

// bloemWalkStat is the walk's fspath.Stat of a link's target.
func bloemWalkStat(ctx context.Context, path string) (os.FileInfo, error) {
	stat := bloemFallbackStat
	return fallbackWalkLookup(ctx, func() (os.FileInfo, error) { return stat(path) })
}

// bloemScanStat is processFile's fspath.Stat of a listed file, bounded for a
// file under a fallback root.
func bloemScanStat(ctx context.Context, path string) (os.FileInfo, error) {
	root, ok := fallbackRootOf(path)
	if !ok {
		return fspath.Stat(path)
	}
	stat := bloemFallbackStat
	return fallbackroots.Lookup(ctx, root, func() (os.FileInfo, error) { return stat(path) })
}
