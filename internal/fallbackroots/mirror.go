package fallbackroots

import (
	"path"
	"path/filepath"
	"strings"
)

// A fallback root can mirror a library folder: the root's files sit at the
// same relative paths as the primary copies they stand in for, under the
// folder its mirrors_prefix names. A harvest of second copies laid out that
// way tells the scanner each copy's primary without reading the copy: the
// scanner attaches a new copy to its primary's item and episodes and takes
// the primary's media info instead of probing it, so a root of copies on
// storage where every read costs can be cataloged without reading it.

// MirrorOf returns the primary path of a file under a root with a
// mirrors_prefix: the prefix joined with the file's path relative to the
// root. It is false for the root itself, for a root without a
// mirrors_prefix, and for a path under no root. It answers from memory.
func (r *Registry) MirrorOf(p string) (string, bool) {
	root, clean, ok := r.lookup(p)
	if !ok || root.MirrorsPrefix == "" || clean == root.Path || root.IsNative() {
		return "", false
	}
	return filepath.Join(root.MirrorsPrefix, clean[len(root.Path):]), true
}

// MirrorOf is Registry.MirrorOf on the process-wide registry. With no
// registry installed, or no root with a mirrors_prefix, it is false for every
// path.
func MirrorOf(p string) (string, bool) {
	return Default().MirrorOf(p)
}

// MirrorOfLogicalPath returns the primary filesystem path of a native storage
// fallback file whose location root is locationPath ("bloem-storage:<uuid>")
// and whose provider-reported logical path is logicalPath. When the root sets
// LogicalPath, that prefix is stripped before joining onto MirrorsPrefix.
func (r *Registry) MirrorOfLogicalPath(locationPath, logicalPath string) (string, bool) {
	root, _, ok := r.lookup(locationPath)
	if !ok || root.MirrorsPrefix == "" || root.Path != locationPath {
		return "", false
	}
	rel, err := cleanLogicalPath(logicalPath)
	if err != nil || rel == "" {
		return "", false
	}
	if root.LogicalPath != "" {
		prefix := root.LogicalPath + "/"
		if !strings.HasPrefix(rel, prefix) {
			return "", false
		}
		rel = strings.TrimPrefix(rel, prefix)
	}
	rel = path.Clean(rel)
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return filepath.Join(root.MirrorsPrefix, filepath.FromSlash(rel)), true
}

// MirrorOfLogicalPath is Registry.MirrorOfLogicalPath on the process-wide registry.
func MirrorOfLogicalPath(locationPath, logicalPath string) (string, bool) {
	return Default().MirrorOfLogicalPath(locationPath, logicalPath)
}
