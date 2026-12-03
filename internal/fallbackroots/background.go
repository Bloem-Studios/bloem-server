package fallbackroots

import (
	"strings"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// SkipsBackgroundReads reports whether the server's background media jobs
// leave path alone: it lies under a fallback root of the process-wide
// registry. A fallback root's files can sit on storage where every read
// costs (a second copy streamed from a remote provider), and they play only
// while the primary copy cannot, so the jobs that read a whole file, or a
// large part of it, ahead of any viewer (seek previews, chapter and marker
// images, intro and credits detection, subtitle prefetch) skip them. The
// scanner's probe of a new file still runs.
//
// With no registry installed, or no roots, it is false for every path, so
// those jobs run as Silo runs them.
func SkipsBackgroundReads(path string) bool {
	return Default().IsFallback(path)
}

// SkipsBackgroundReadsSQL is SkipsBackgroundReads as an SQL condition over
// column, for a job queued by one set-based statement rather than file by
// file: it is true for a path under a fallback root of the process-wide
// registry. Its values are bound from $firstArg on, four per root, and
// returned in order. It returns "" and no values when no root is registered,
// so the caller's statement stays as Silo writes it.
func SkipsBackgroundReadsSQL(column string, firstArg int) (string, []any) {
	roots := Default().Roots()
	if len(roots) == 0 {
		return "", nil
	}
	paths := make([]string, len(roots))
	for i, root := range roots {
		paths[i] = root.Path
	}
	clauses, args := pathscope.RangeCoverageClauses(column, paths, firstArg)
	return "(" + strings.Join(clauses, " OR ") + ")", args
}
