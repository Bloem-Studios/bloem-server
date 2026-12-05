package fallbackroots

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

func TestParseNativeRoots(t *testing.T) {
	srcA := uuid.New().String()
	srcB := uuid.New().String()

	raw := `[
		{"library_id": 2, "source_key": "` + srcA + `", "directory_id": "d:bW92aWVz", "logical_path": "/movies/", "mirrors_prefix": "/mnt/media/movies"},
		{"library_id": 3, "source_key": "` + srcB + `"},
		{"library_id": 4, "path": "/mnt/fallback/extra"}
	]`
	roots, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(roots) != 3 {
		t.Fatalf("len(roots) = %d, want 3", len(roots))
	}
	if !roots[0].IsNative() || roots[0].SourceKey != srcA || roots[0].DirectoryID != "d:bW92aWVz" || roots[0].LogicalPath != "movies" || roots[0].MirrorsPrefix != "/mnt/media/movies" || roots[0].Path != "" {
		t.Fatalf("unexpected native root 0: %+v", roots[0])
	}
	if !roots[1].IsNative() || roots[1].SourceKey != srcB || roots[1].DirectoryID != "" || roots[1].LogicalPath != "" {
		t.Fatalf("unexpected native root 1: %+v", roots[1])
	}
	if roots[2].IsNative() || roots[2].Path != "/mnt/fallback/extra" {
		t.Fatalf("unexpected fs root 2: %+v", roots[2])
	}

	norm, err := Normalize(raw)
	if err != nil {
		t.Fatalf("Normalize failed: %v", err)
	}
	roundTrip, err := Parse(norm)
	if err != nil || len(roundTrip) != 3 {
		t.Fatalf("round-trip Normalize->Parse failed: len=%d err=%v", len(roundTrip), err)
	}

	// Runtime Path on a native root is stripped by encode so SyncResult re-validation stays idempotent.
	roots[0].Path = "bloem-storage:" + uuid.New().String()
	if _, err := Parse(encode(roots)); err != nil {
		t.Fatalf("Parse(encode(runtimeRoots)) failed: %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"both_path_and_source", `[{"library_id": 1, "path": "/fb", "source_key": "` + srcA + `"}]`},
		{"neither_path_nor_source", `[{"library_id": 1}]`},
		{"bad_uuid", `[{"library_id": 1, "source_key": "not-a-uuid"}]`},
		{"nil_uuid", `[{"library_id": 1, "source_key": "00000000-0000-0000-0000-000000000000"}]`},
		{"dir_id_on_fs_root", `[{"library_id": 1, "path": "/fb", "directory_id": "root"}]`},
		{"logical_path_on_fs_root", `[{"library_id": 1, "path": "/fb", "logical_path": "movies"}]`},
		{"traversal_logical_path", `[{"library_id": 1, "source_key": "` + srcA + `", "logical_path": "../escape"}]`},
		{"duplicate_lib_source", `[{"library_id": 1, "source_key": "` + srcA + `"},{"library_id": 1, "source_key": "` + srcA + `"}]`},
		{"mirrors_inside_fs_root", `[{"library_id": 1, "path": "/fb"},{"library_id": 2, "source_key": "` + srcA + `", "mirrors_prefix": "/fb/movies"}]`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.raw); err == nil {
				t.Fatalf("Parse(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestRegistryNativeMatchingAndMirrorOfLogicalPath(t *testing.T) {
	locID := uuid.New()
	otherLocID := uuid.New()
	locPath := "bloem-storage:" + locID.String()
	otherLocPath := "bloem-storage:" + otherLocID.String()
	srcKey := uuid.New().String()

	reg := NewRegistry([]Root{
		{
			LibraryID:     2,
			Path:          locPath,
			SourceKey:     srcKey,
			LogicalPath:   "movies",
			MirrorsPrefix: "/mnt/media/movies",
		},
	})

	scopedFile := locPath + "/" + strings.Repeat("a", 64)
	otherScopedFile := otherLocPath + "/" + strings.Repeat("a", 64)
	unscopedFile := "bloem-storage:" + strings.Repeat("b", 64)

	if !reg.IsFallback(scopedFile) {
		t.Fatalf("IsFallback(%q) = false, want true", scopedFile)
	}
	if root, ok := reg.RootOf(scopedFile); !ok || root != locPath {
		t.Fatalf("RootOf(%q) = %q, %v; want %q, true", scopedFile, root, ok, locPath)
	}
	if reg.IsFallback(otherScopedFile) {
		t.Fatalf("IsFallback(%q) = true, want false", otherScopedFile)
	}
	if reg.IsFallback(unscopedFile) {
		t.Fatalf("IsFallback(%q) = true, want false", unscopedFile)
	}

	// Verify SQL range bounds match scopedFile and reject otherScopedFile / unscopedFile.
	lower, upper := pathscope.DescendantRange(locPath)
	if !(scopedFile >= lower && scopedFile < upper) {
		t.Fatalf("scopedFile %q outside DescendantRange [%q, %q)", scopedFile, lower, upper)
	}
	if otherScopedFile >= lower && otherScopedFile < upper {
		t.Fatalf("otherScopedFile %q matched DescendantRange [%q, %q)", otherScopedFile, lower, upper)
	}
	if unscopedFile >= lower && unscopedFile < upper {
		t.Fatalf("unscopedFile %q matched DescendantRange [%q, %q)", unscopedFile, lower, upper)
	}

	// MirrorOf must NOT map opaque catalog hashes, only MirrorOfLogicalPath maps logical paths.
	if got, ok := reg.MirrorOf(scopedFile); ok || got != "" {
		t.Fatalf("MirrorOf(native) = %q, %v; want empty, false", got, ok)
	}
	if got, ok := reg.MirrorOfLogicalPath(locPath, "movies/Dune (2021)/Dune (2021).mkv"); !ok || got != "/mnt/media/movies/Dune (2021)/Dune (2021).mkv" {
		t.Fatalf("MirrorOfLogicalPath = %q, %v", got, ok)
	}
	if got, ok := reg.MirrorOfLogicalPath(locPath, "tv-shows/Wrong/Ep.mkv"); ok || got != "" {
		t.Fatalf("MirrorOfLogicalPath wrong prefix = %q, %v; want false", got, ok)
	}
	if got, ok := reg.MirrorOfLogicalPath(locPath, "movies/../escape.mkv"); ok || got != "" {
		t.Fatalf("MirrorOfLogicalPath traversal = %q, %v; want false", got, ok)
	}
	if got, ok := reg.MirrorOfLogicalPath(otherLocPath, "movies/Dune (2021)/Dune.mkv"); ok || got != "" {
		t.Fatalf("MirrorOfLogicalPath unknown location = %q, %v; want false", got, ok)
	}

	// Root without LogicalPath joins directly onto MirrorsPrefix.
	regWhole := NewRegistry([]Root{
		{
			LibraryID:     3,
			Path:          otherLocPath,
			SourceKey:     srcKey,
			MirrorsPrefix: "/mnt/media/tv",
		},
	})
	if got, ok := regWhole.MirrorOfLogicalPath(otherLocPath, "Show (2024)/Season 01/S01E01.mkv"); !ok || got != "/mnt/media/tv/Show (2024)/Season 01/S01E01.mkv" {
		t.Fatalf("MirrorOfLogicalPath (whole root) = %q, %v", got, ok)
	}
}
