package fallbackroots

import (
	"slices"
	"testing"
)

func TestMirrorOfMapsRelativePath(t *testing.T) {
	r := NewRegistry([]Root{
		{LibraryID: 2, Path: "/fb/harvest-tv", MirrorsPrefix: "/ceph"},
		{LibraryID: 2, Path: "/fb/tv-shows"},
	})
	for _, tc := range []struct {
		path, want string
		ok         bool
	}{
		{"/fb/harvest-tv/television/00s/Show (2001)/Season 01/Show - S01E01.mkv", "/ceph/television/00s/Show (2001)/Season 01/Show - S01E01.mkv", true},
		{"/fb/harvest-tv/a.mkv", "/ceph/a.mkv", true},
		{"/fb/harvest-tv/x/../b.mkv", "/ceph/b.mkv", true},
		// The root itself is no file under it.
		{"/fb/harvest-tv", "", false},
		{"/fb/harvest-tv/", "", false},
		// A root without mirrors_prefix mirrors nothing.
		{"/fb/tv-shows/Show/a.mkv", "", false},
		// Outside every root, by path component.
		{"/fb/harvest-tv2/a.mkv", "", false},
		{"/ceph/a.mkv", "", false},
		{"relative/a.mkv", "", false},
		{"", "", false},
	} {
		got, ok := r.MirrorOf(tc.path)
		if got != tc.want || ok != tc.ok {
			t.Errorf("MirrorOf(%q) = %q, %v; want %q, %v", tc.path, got, ok, tc.want, tc.ok)
		}
	}

	var none *Registry
	if got, ok := none.MirrorOf("/fb/harvest-tv/a.mkv"); ok || got != "" {
		t.Errorf("a nil registry mirrors %q", got)
	}

	previous := Default()
	t.Cleanup(func() { SetDefault(previous) })
	SetDefault(nil)
	if _, ok := MirrorOf("/fb/harvest-tv/a.mkv"); ok {
		t.Error("no default registry must mirror nothing")
	}
	SetDefault(r)
	if got, ok := MirrorOf("/fb/harvest-tv/a.mkv"); !ok || got != "/ceph/a.mkv" {
		t.Errorf("MirrorOf through the default registry = %q, %v", got, ok)
	}
}

func TestSettingRejectsRelativeMirrorsPrefix(t *testing.T) {
	bad := map[string]string{
		"relative":       `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"ceph/tv"}]`,
		"empty":          `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":""}]`,
		"blank":          `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"  "}]`,
		"not a string":   `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":1}]`,
		"nul byte":       `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/ce\u0000ph"}]`,
		"the root":       `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/fb/tv"}]`,
		"inside root":    `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/fb/tv/ceph"}]`,
		"another root":   `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/fb/movies"},{"library_id":2,"path":"/fb/movies"}]`,
		"inside another": `[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/fb/movies/x"},{"library_id":2,"path":"/fb/movies"}]`,
	}
	for name, raw := range bad {
		if _, err := Parse(raw); err == nil {
			t.Errorf("%s: Parse(%s) accepted it", name, raw)
		}
	}

	roots, err := Parse(`[{"library_id":1,"path":"/fb/tv","mirrors_prefix":"/ceph/"},{"library_id":2,"path":"/fb/movies"}]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{{LibraryID: 1, Path: "/fb/tv", MirrorsPrefix: "/ceph"}, {LibraryID: 2, Path: "/fb/movies"}}
	if !slices.Equal(roots, want) {
		t.Fatalf("Parse = %v, want %v", roots, want)
	}

	// An entry without mirrors_prefix is stored exactly as before; one with
	// it keeps it, cleaned.
	for raw, canonical := range map[string]string{
		`[{"library_id":3,"path":"/fb/movies"}]`:                            `[{"library_id":3,"path":"/fb/movies"}]`,
		`[{"library_id":3,"path":"/fb/movies","mirrors_prefix":null}]`:      `[{"library_id":3,"path":"/fb/movies"}]`,
		`[{"path":"/fb/tv/","library_id":3,"mirrors_prefix":"/ceph//tv/"}]`: `[{"library_id":3,"path":"/fb/tv","mirrors_prefix":"/ceph/tv"}]`,
	} {
		got, err := Normalize(raw)
		if err != nil || got != canonical {
			t.Errorf("Normalize(%s) = %s, %v; want %s", raw, got, err, canonical)
		}
	}
}
