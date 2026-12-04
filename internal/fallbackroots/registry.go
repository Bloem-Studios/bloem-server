// Package fallbackroots holds a library's fallback roots: extra root folders
// (for example a folder of links into another storage system) whose files are
// hidden second copies of the library's episodes and movies, used only when
// the primary copy cannot play. The roots come from the server setting
// bloem.fallback_roots, a JSON array of {"library_id": int, "path": string},
// each with an optional "mirrors_prefix" (mirror.go).
//
// The Registry answers "is this path under a fallback root?" from memory, so
// hot paths never touch the database or the filesystem. Sync keeps the
// configured roots registered as library paths (media_folder_paths rows) so
// the scanner catalogs their files, and removes only rows it added itself.
// Nothing here assumes a storage system or a path layout.
package fallbackroots

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// SettingKey is the server setting that lists the fallback roots.
const SettingKey = "bloem.fallback_roots"

// maxRoots bounds the setting; each root is a library path and a scan scope.
const maxRoots = 256

// Root is one fallback root: an absolute, cleaned folder whose files belong
// to the library as hidden fallback versions.
type Root struct {
	LibraryID int    `json:"library_id"`
	Path      string `json:"path"`
	// MirrorsPrefix, when set, is an absolute, cleaned folder the root
	// mirrors: the file at Path/rel is a copy of the file at
	// MirrorsPrefix/rel (MirrorOf). It lives only in the setting; the
	// database tracks a root by library and path (key).
	MirrorsPrefix string `json:"mirrors_prefix,omitempty"`
}

// key is the root as the database tracks it: its library and path.
func (r Root) key() Root { return Root{LibraryID: r.LibraryID, Path: r.Path} }

type rootJSON struct {
	LibraryID     *int    `json:"library_id"`
	Path          *string `json:"path"`
	MirrorsPrefix *string `json:"mirrors_prefix"`
}

// Parse validates the setting's value. Empty, whitespace and JSON null mean
// no roots. Every root needs a positive library_id and an absolute path other
// than the filesystem root; paths are cleaned, and no root may equal or
// contain another. A mirrors_prefix, when given (JSON null is none), must be
// an absolute path outside every root, and is cleaned. Whether the library
// exists is checked by Sync.
func Parse(raw string) ([]Root, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var entries []*rootJSON
	if err := dec.Decode(&entries); err != nil {
		return nil, fmt.Errorf("%s must be a JSON array of {\"library_id\": number, \"path\": string, \"mirrors_prefix\": optional string}: %w", SettingKey, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s must hold a single JSON array", SettingKey)
	}
	if len(entries) > maxRoots {
		return nil, fmt.Errorf("%s may list at most %d roots", SettingKey, maxRoots)
	}
	roots := make([]Root, 0, len(entries))
	for i, e := range entries {
		if e == nil || e.LibraryID == nil || e.Path == nil {
			return nil, fmt.Errorf("%s entry %d needs library_id and path", SettingKey, i)
		}
		if *e.LibraryID <= 0 {
			return nil, fmt.Errorf("%s entry %d: library_id must be positive", SettingKey, i)
		}
		p := strings.TrimSpace(*e.Path)
		if p == "" || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
			return nil, fmt.Errorf("%s entry %d: path must be an absolute path", SettingKey, i)
		}
		p = filepath.Clean(p)
		if p == string(filepath.Separator) {
			return nil, fmt.Errorf("%s entry %d: path must not be the filesystem root", SettingKey, i)
		}
		for _, other := range roots {
			if other.Path == p {
				return nil, fmt.Errorf("%s lists %s twice", SettingKey, p)
			}
			if under(p, other.Path) || under(other.Path, p) {
				return nil, fmt.Errorf("%s roots %s and %s overlap", SettingKey, other.Path, p)
			}
		}
		root := Root{LibraryID: *e.LibraryID, Path: p}
		if e.MirrorsPrefix != nil {
			m := strings.TrimSpace(*e.MirrorsPrefix)
			if m == "" || !filepath.IsAbs(m) || strings.ContainsRune(m, 0) {
				return nil, fmt.Errorf("%s entry %d: mirrors_prefix must be an absolute path", SettingKey, i)
			}
			m = filepath.Clean(m)
			if m == string(filepath.Separator) {
				return nil, fmt.Errorf("%s entry %d: mirrors_prefix must not be the filesystem root", SettingKey, i)
			}
			root.MirrorsPrefix = m
		}
		roots = append(roots, root)
	}
	for _, root := range roots {
		if root.MirrorsPrefix == "" {
			continue
		}
		for _, other := range roots {
			if root.MirrorsPrefix == other.Path || under(root.MirrorsPrefix, other.Path) {
				return nil, fmt.Errorf("%s: mirrors_prefix %s of root %s lies in fallback root %s", SettingKey, root.MirrorsPrefix, root.Path, other.Path)
			}
		}
	}
	return roots, nil
}

// Normalize validates raw and returns its canonical stored form: a compact
// JSON array, "[]" when empty.
func Normalize(raw string) (string, error) {
	roots, err := Parse(raw)
	if err != nil {
		return "", err
	}
	return encode(roots), nil
}

func encode(roots []Root) string {
	if len(roots) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(roots) // Root holds an int and strings: it cannot fail.
	return string(b)
}

// under reports whether p is strictly inside root. Both are cleaned.
func under(p, root string) bool {
	return len(p) > len(root) && strings.HasPrefix(p, root) && p[len(root)] == filepath.Separator
}

// Registry is the in-memory set of fallback roots. Reads are lock-free; a
// nil Registry holds no roots.
type Registry struct {
	state atomic.Pointer[registryState]
}

type registryState struct {
	roots []Root // sorted by path
}

// NewRegistry returns a registry holding roots (cleaned by Parse).
func NewRegistry(roots []Root) *Registry {
	r := &Registry{}
	r.Set(roots)
	return r
}

// Set replaces the roots and reports whether they changed.
func (r *Registry) Set(roots []Root) bool {
	next := slices.Clone(roots)
	slices.SortFunc(next, func(a, b Root) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return a.LibraryID - b.LibraryID
	})
	old := r.state.Swap(&registryState{roots: next})
	return old == nil || !slices.Equal(old.roots, next)
}

// IsFallback reports whether path is a fallback root or lies under one. The
// match is by path component, so /fb/movies2 is not under /fb/movies. It
// never touches the filesystem or the database.
func (r *Registry) IsFallback(path string) bool {
	_, ok := r.RootOf(path)
	return ok
}

// RootOf returns the fallback root path is or lies under, matched as
// IsFallback matches it.
func (r *Registry) RootOf(path string) (string, bool) {
	root, _, ok := r.lookup(path)
	return root.Path, ok
}

// lookup returns the root path is or lies under, and path cleaned.
func (r *Registry) lookup(path string) (Root, string, bool) {
	if r == nil || path == "" {
		return Root{}, "", false
	}
	s := r.state.Load()
	if s == nil || len(s.roots) == 0 || !filepath.IsAbs(path) {
		return Root{}, "", false
	}
	path = filepath.Clean(path)
	for _, root := range s.roots {
		if path == root.Path || under(path, root.Path) {
			return root, path, true
		}
	}
	return Root{}, "", false
}

// Roots returns a copy of the roots, sorted by path.
func (r *Registry) Roots() []Root {
	if r == nil {
		return nil
	}
	s := r.state.Load()
	if s == nil {
		return nil
	}
	return slices.Clone(s.roots)
}

// Ranges returns, per root in Roots order, the bytewise bounds of the paths
// under it (pathscope.DescendantRange): a path is under root i when
// lows[i] <= path < highs[i] with PostgreSQL's ~>=~ and ~<~ operators. The
// root itself sorts below its range; callers matching it add path = root.
func (r *Registry) Ranges() (lows, highs []string) {
	roots := r.Roots()
	lows = make([]string, len(roots))
	highs = make([]string, len(roots))
	for i, root := range roots {
		lows[i], highs[i] = pathscope.DescendantRange(root.Path)
	}
	return lows, highs
}

var defaultRegistry atomic.Pointer[Registry]

// SetDefault installs the process-wide registry; nil removes it.
func SetDefault(r *Registry) { defaultRegistry.Store(r) }

// Default returns the process-wide registry, or nil (which holds no roots).
func Default() *Registry { return defaultRegistry.Load() }
