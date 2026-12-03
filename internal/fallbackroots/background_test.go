package fallbackroots

import (
	"strings"
	"testing"
)

func TestSkipsBackgroundReadsUnderFallbackRoot(t *testing.T) {
	t.Cleanup(func() { SetDefault(nil) })
	const episode = "/mnt/fallback/library/tv-shows/Show/Season 01/Show - S01E01.mkv"
	const ceph = "/mnt/media/tv-shows/Show/Season 01/Show - S01E01.mkv"

	SetDefault(nil)
	if SkipsBackgroundReads(episode) {
		t.Fatal("with no registry, a path under the would-be root skips background reads")
	}

	SetDefault(NewRegistry([]Root{{LibraryID: 2, Path: "/mnt/fallback/library/tv-shows"}}))
	if !SkipsBackgroundReads(episode) {
		t.Fatal("a file under the fallback root does not skip background reads")
	}
	for _, path := range []string{ceph, "/mnt/fallback/library/tv-shows2/x.mkv", "", "relative/x.mkv"} {
		if SkipsBackgroundReads(path) {
			t.Errorf("%q skips background reads", path)
		}
	}
}

func TestSkipsBackgroundReadsSQLMatchesRoots(t *testing.T) {
	t.Cleanup(func() { SetDefault(nil) })

	SetDefault(nil)
	if condition, args := SkipsBackgroundReadsSQL("mf.file_path", 4); condition != "" || args != nil {
		t.Fatalf("with no registry: %q %v, want no condition", condition, args)
	}
	SetDefault(NewRegistry(nil))
	if condition, args := SkipsBackgroundReadsSQL("mf.file_path", 4); condition != "" || args != nil {
		t.Fatalf("with no roots: %q %v, want no condition", condition, args)
	}

	SetDefault(NewRegistry([]Root{{LibraryID: 2, Path: "/fb/tv"}, {LibraryID: 3, Path: "/fb/movies"}}))
	condition, args := SkipsBackgroundReadsSQL("mf.file_path", 4)
	// Roots in path order, four values each from $4.
	if len(args) != 8 || args[0] != "/fb/movies" || args[4] != "/fb/tv" {
		t.Fatalf("args = %v", args)
	}
	for _, want := range []string{"mf.file_path = $4", "$11", " OR "} {
		if !strings.Contains(condition, want) {
			t.Errorf("condition %q lacks %q", condition, want)
		}
	}
	if strings.Contains(condition, "$12") || strings.Contains(condition, "$3") {
		t.Errorf("condition %q binds outside $4..$11", condition)
	}
}
