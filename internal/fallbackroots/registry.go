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
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// SettingKey is the server setting that lists the fallback roots.
const SettingKey = "bloem.fallback_roots"

// maxRoots bounds the setting; each root is a library path and a scan scope.
const maxRoots = 256

// Root is one fallback root: either an absolute, cleaned folder whose files
// belong to the library as hidden fallback versions, or a native storage
// fallback location identified by source_key (and optional directory_id /
// logical_path), whose runtime Path is "bloem-storage:<location_id>".
type Root struct {
	LibraryID int    `json:"library_id"`
	Path      string `json:"path,omitempty"`
	// SourceKey identifies a native storage source (UUID) when this fallback
	// root is backed by a native storage plugin instead of a filesystem path.
	SourceKey   string `json:"source_key,omitempty"`
	DirectoryID string `json:"directory_id,omitempty"`
	LogicalPath string `json:"logical_path,omitempty"`
	// MirrorsPrefix, when set, is an absolute, cleaned folder the root
	// mirrors: the file at Path/rel (or native logical path rel) is a copy of
	// the file at MirrorsPrefix/rel (MirrorOf / MirrorOfLogicalPath). It lives
	// only in the setting; the database tracks a root by library and path or
	// source_key.
	MirrorsPrefix string `json:"mirrors_prefix,omitempty"`
}

// IsNative reports whether this fallback root is backed by a native storage source.
func (r Root) IsNative() bool { return r.SourceKey != "" }

// key is the root as the database tracks it: its library and path (or source_key).
func (r Root) key() Root {
	if r.IsNative() {
		return Root{LibraryID: r.LibraryID, SourceKey: r.SourceKey}
	}
	return Root{LibraryID: r.LibraryID, Path: r.Path}
}

type rootJSON struct {
	LibraryID     *int    `json:"library_id"`
	Path          *string `json:"path"`
	SourceKey     *string `json:"source_key"`
	DirectoryID   *string `json:"directory_id"`
	LogicalPath   *string `json:"logical_path"`
	MirrorsPrefix *string `json:"mirrors_prefix"`
}

// Parse validates the setting's value. Empty, whitespace and JSON null mean
// no roots. Every root needs a positive library_id and either an absolute path
// other than the filesystem root OR a native storage source_key UUID (with
// optional directory_id and logical_path). Filesystem paths are cleaned, and
// no filesystem root may equal or contain another; no native root may repeat
// the same (library_id, source_key). A mirrors_prefix, when given (JSON null
// is none), must be an absolute path outside every filesystem root, and is
// cleaned. Whether the library or source exists is checked by Sync.
func Parse(raw string) ([]Root, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var entries []*rootJSON
	if err := dec.Decode(&entries); err != nil {
		return nil, fmt.Errorf("%s must be a JSON array of fallback root objects: %w", SettingKey, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s must hold a single JSON array", SettingKey)
	}
	if len(entries) > maxRoots {
		return nil, fmt.Errorf("%s may list at most %d roots", SettingKey, maxRoots)
	}
	roots := make([]Root, 0, len(entries))
	for i, e := range entries {
		if e == nil || e.LibraryID == nil {
			return nil, fmt.Errorf("%s entry %d needs library_id and either path or source_key", SettingKey, i)
		}
		if *e.LibraryID <= 0 {
			return nil, fmt.Errorf("%s entry %d: library_id must be positive", SettingKey, i)
		}
		hasPath := e.Path != nil && strings.TrimSpace(*e.Path) != ""
		hasSource := e.SourceKey != nil && strings.TrimSpace(*e.SourceKey) != ""
		if hasPath == hasSource {
			return nil, fmt.Errorf("%s entry %d must specify exactly one of path or source_key", SettingKey, i)
		}
		var root Root
		var parseErr error
		if hasPath {
			root, parseErr = parseFilesystemRoot(i, e, roots)
		} else {
			root, parseErr = parseNativeRoot(i, e, roots)
		}
		if parseErr != nil {
			return nil, parseErr
		}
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
			if other.IsNative() {
				continue
			}
			if root.MirrorsPrefix == other.Path || under(root.MirrorsPrefix, other.Path) {
				return nil, fmt.Errorf("%s: mirrors_prefix %s of root %s lies in fallback root %s", SettingKey, root.MirrorsPrefix, root.describe(), other.Path)
			}
		}
	}
	return roots, nil
}

func (r Root) describe() string {
	if r.IsNative() {
		return "source:" + r.SourceKey
	}
	return r.Path
}

func parseFilesystemRoot(i int, e *rootJSON, roots []Root) (Root, error) {
	if e.DirectoryID != nil || e.LogicalPath != nil {
		return Root{}, fmt.Errorf("%s entry %d: directory_id and logical_path apply only to source_key roots", SettingKey, i)
	}
	p := strings.TrimSpace(*e.Path)
	if p == "" || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		return Root{}, fmt.Errorf("%s entry %d: path must be an absolute path", SettingKey, i)
	}
	p = filepath.Clean(p)
	if p == string(filepath.Separator) {
		return Root{}, fmt.Errorf("%s entry %d: path must not be the filesystem root", SettingKey, i)
	}
	for _, other := range roots {
		if other.IsNative() {
			continue
		}
		if other.Path == p {
			return Root{}, fmt.Errorf("%s lists %s twice", SettingKey, p)
		}
		if under(p, other.Path) || under(other.Path, p) {
			return Root{}, fmt.Errorf("%s roots %s and %s overlap", SettingKey, other.Path, p)
		}
	}
	return Root{LibraryID: *e.LibraryID, Path: p}, nil
}

func parseNativeRoot(i int, e *rootJSON, roots []Root) (Root, error) {
	if e.Path != nil {
		return Root{}, fmt.Errorf("%s entry %d must specify exactly one of path or source_key", SettingKey, i)
	}
	parsedKey, err := uuid.Parse(strings.TrimSpace(*e.SourceKey))
	if err != nil || parsedKey == uuid.Nil {
		return Root{}, fmt.Errorf("%s entry %d: source_key must be a valid UUID", SettingKey, i)
	}
	root := Root{LibraryID: *e.LibraryID, SourceKey: parsedKey.String()}
	if e.DirectoryID != nil {
		dirID := strings.TrimSpace(*e.DirectoryID)
		if len(dirID) > 1024 || strings.ContainsRune(dirID, 0) || !utf8.ValidString(dirID) {
			return Root{}, fmt.Errorf("%s entry %d: invalid directory_id", SettingKey, i)
		}
		root.DirectoryID = dirID
	}
	if e.LogicalPath != nil {
		lp, err := cleanLogicalPath(*e.LogicalPath)
		if err != nil {
			return Root{}, fmt.Errorf("%s entry %d: %w", SettingKey, i, err)
		}
		root.LogicalPath = lp
	}
	for _, other := range roots {
		if other.IsNative() && other.LibraryID == root.LibraryID && other.SourceKey == root.SourceKey {
			return Root{}, fmt.Errorf("%s lists library %d source_key %s twice", SettingKey, root.LibraryID, root.SourceKey)
		}
	}
	return root, nil
}

func cleanLogicalPath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" || s == "." {
		return "", nil
	}
	if len(s) > 4096 || strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\\') || !utf8.ValidString(s) {
		return "", errors.New("invalid logical_path")
	}
	s = strings.Trim(s, "/")
	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == "" {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("logical_path must stay relative")
	}
	return cleaned, nil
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
	clean := make([]Root, len(roots))
	for i, r := range roots {
		if r.IsNative() {
			r.Path = ""
		}
		clean[i] = r
	}
	b, _ := json.Marshal(clean) // Root holds an int and strings: it cannot fail.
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
func (r *Registry) lookup(p string) (Root, string, bool) {
	if r == nil || p == "" {
		return Root{}, "", false
	}
	s := r.state.Load()
	if s == nil || len(s.roots) == 0 {
		return Root{}, "", false
	}
	if strings.HasPrefix(p, "bloem-storage:") {
		for _, root := range s.roots {
			if root.Path != "" && (p == root.Path || under(p, root.Path)) {
				return root, p, true
			}
		}
		return Root{}, "", false
	}
	if !filepath.IsAbs(p) {
		return Root{}, "", false
	}
	p = filepath.Clean(p)
	for _, root := range s.roots {
		if root.Path != "" && (p == root.Path || under(p, root.Path)) {
			return root, p, true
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
