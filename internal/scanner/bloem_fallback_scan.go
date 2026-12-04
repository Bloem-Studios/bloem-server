package scanner

import (
	"context"
	"errors"
	"log/slog"
	"os"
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

// bloemWalkRoot is the walk of one walk root (walkLogicalTree from the
// root). A walk root under a fallback root whose storage does not answer is
// not walked; a walk whose lookups find it not answering is ended there, and
// what it listed under walkRoot is dropped. Either way walkRoot becomes a
// walk failure, so nothing under it is reconciled, and the skip is logged
// once. Any other walk root is walked as Silo walks it.
func bloemWalkRoot(
	ctx context.Context,
	walkRoot string,
	mode walkMode,
	visitedPhysicalDirs map[string]struct{},
	rules []ignoreRules,
	filePaths *[]string,
	walkFailures *[]string,
	sidecars SidecarListing,
) error {
	root, ok := fallbackRootOf(walkRoot)
	if !ok {
		return walkLogicalTree(ctx, walkRoot, walkRoot, mode, visitedPhysicalDirs, rules, filePaths, walkFailures, sidecars, fspath.ReadDir)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !fallbackroots.Reachable(ctx, root) {
		if err := ctx.Err(); err != nil {
			return err
		}
		slog.WarnContext(ctx, "scanner: fallback root storage is not answering; skipping it for this scan", "component", "scanner",
			"root", root, "scope", walkRoot)
		recordWalkFailure(walkFailures, walkRoot)
		return nil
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
	var rootSidecars SidecarListing
	if sidecars != nil {
		rootSidecars = make(SidecarListing)
	}
	err := walkLogicalTree(walkCtx, walkRoot, walkRoot, mode, rootVisited, rules, filePaths, walkFailures, rootSidecars, readDir)
	if cause := context.Cause(walkCtx); ctx.Err() == nil && errors.Is(cause, fallbackroots.ErrUnreachable) {
		slog.WarnContext(ctx, "scanner: fallback root storage stopped answering; skipping it for this scan", "component", "scanner",
			"root", root, "scope", walkRoot, "error", cause)
		*filePaths = (*filePaths)[:files]
		*walkFailures = (*walkFailures)[:failures]
		recordWalkFailure(walkFailures, walkRoot)
		return nil
	}
	for k := range rootVisited {
		visitedPhysicalDirs[k] = struct{}{}
	}
	for k, v := range rootSidecars {
		sidecars[k] = v
	}
	return err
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
