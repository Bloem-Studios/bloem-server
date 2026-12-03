package catalog

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

const (
	testFallbackPrimaryRoot = "/bloem-fallback-test/primary"
	testFallbackRoot        = "/bloem-fallback-test/fallback"
)

// useTestFallbackRoots installs a registry holding testFallbackRoot for the
// test and an empty storage-trouble tracker, restoring both afterwards.
func useTestFallbackRoots(t *testing.T) *storagetrouble.Tracker {
	t.Helper()
	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	tracker := storagetrouble.New(storagetrouble.Options{})
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: testFallbackRoot}}))
	storagetrouble.SetDefault(tracker)
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})
	return tracker
}

func fallbackTestFiles() (primary, fallback *models.MediaFile) {
	primary = &models.MediaFile{ID: 10, ContentID: "movie", MediaFolderID: 1, FilePath: testFallbackPrimaryRoot + "/Movie (2020)/Movie.mkv", Resolution: "1080p"}
	fallback = &models.MediaFile{ID: 11, ContentID: "movie", MediaFolderID: 1, FilePath: testFallbackRoot + "/Movie (2020)/Movie.mkv", Resolution: "1080p"}
	return primary, fallback
}

func fileIDs(files []*models.MediaFile) []int {
	ids := make([]int, 0, len(files))
	for _, file := range files {
		ids = append(ids, file.ID)
	}
	return ids
}

func TestHideFallbackWhenPrimaryPresent(t *testing.T) {
	useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	other := &models.MediaFile{ID: 12, ContentID: "movie", MediaFolderID: 1, FilePath: testFallbackPrimaryRoot + "/Movie (2020)/Movie 2160p.mkv", Resolution: "2160p"}
	files := []*models.MediaFile{fallback, other, primary}

	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{12, 10}) {
		t.Fatalf("HideFallbackVersions = %v, want the primaries in order [12 10]", got)
	}
	if got := fileIDs(files); !slices.Equal(got, []int{11, 12, 10}) {
		t.Fatalf("input changed to %v", got)
	}
	// The access filter's fast path for an unrestricted viewer hides it too.
	if got := fileIDs(FilterMediaFilesByAccess(files, AccessFilter{})); !slices.Equal(got, []int{12, 10}) {
		t.Fatalf("FilterMediaFilesByAccess = %v, want [12 10]", got)
	}
	if got := fileIDs(FilterMediaFilesByAccess(files, AccessFilter{AllowedLibraryIDs: []int{1}})); !slices.Equal(got, []int{12, 10}) {
		t.Fatalf("restricted FilterMediaFilesByAccess = %v, want [12 10]", got)
	}
}

func TestKeepFallbackWhenPrimaryMissing(t *testing.T) {
	useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	primary.MissingSince = new(time.Now())
	files := []*models.MediaFile{primary, fallback}

	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{10, 11}) {
		t.Fatalf("HideFallbackVersions = %v, want both [10 11]", got)
	}
}

// A primary in trouble hides behind its healthy copy, which is then the
// item's one version; once the trouble clears, the primary hides the copy
// again.
func TestTroubledPrimaryHidesBehindFallback(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	files := []*models.MediaFile{primary, fallback}
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")

	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{11}) {
		t.Fatalf("HideFallbackVersions = %v, want the copy alone [11]", got)
	}
	if got := fileIDs(FilterMediaFilesByAccess(files, AccessFilter{})); !slices.Equal(got, []int{11}) {
		t.Fatalf("FilterMediaFilesByAccess = %v, want the copy alone [11]", got)
	}

	storagetrouble.SetDefault(storagetrouble.New(storagetrouble.Options{}))
	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{10}) {
		t.Fatalf("HideFallbackVersions after the trouble cleared = %v, want the primary [10]", got)
	}
}

func TestTroubledPrimaryFileHidesBehindFallback(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	files := []*models.MediaFile{primary, fallback}
	tracker.RecordFileFailure(primary.ID, primary.FilePath)
	tracker.RecordFileFailure(primary.ID, primary.FilePath)

	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{11}) {
		t.Fatalf("HideFallbackVersions = %v, want the copy alone [11]", got)
	}
}

// The last playable version is never hidden: a primary in trouble stays when
// its copy is in trouble too, missing, or in a library the viewer cannot
// reach, and the copy stays beside it.
func TestTroubledPrimaryKeptWithoutHealthyFallback(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	files := []*models.MediaFile{primary, fallback}
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackRoot}, "test")
	// Both in trouble: the item shows one version, the primary, not two
	// that cannot play.
	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{10}) {
		t.Fatalf("both in trouble: HideFallbackVersions = %v, want the primary alone [10]", got)
	}

	tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(tracker)
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")
	missing := *fallback
	missing.MissingSince = new(time.Now())
	if got := fileIDs(HideFallbackVersions([]*models.MediaFile{primary, &missing})); !slices.Equal(got, []int{10, 11}) {
		t.Fatalf("copy missing: HideFallbackVersions = %v, want both [10 11]", got)
	}

	elsewhere := *fallback
	elsewhere.MediaFolderID = 2
	viewer := AccessFilter{DisabledLibraryIDs: []int{2}}
	if got := fileIDs(HideFallbackVersionsFor([]*models.MediaFile{primary, &elsewhere}, viewer)); !slices.Equal(got, []int{10, 11}) {
		t.Fatalf("copy out of reach: HideFallbackVersionsFor = %v, want both [10 11]", got)
	}
	if got := fileIDs(FilterMediaFilesByAccess([]*models.MediaFile{primary, &elsewhere}, viewer)); !slices.Equal(got, []int{10}) {
		t.Fatalf("copy out of reach: FilterMediaFilesByAccess = %v, want the primary [10]", got)
	}
}

// Beside a healthy primary, both the copy and a primary in trouble are
// hidden.
func TestTroubledPrimaryHiddenBesideHealthyPrimary(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	healthy := &models.MediaFile{ID: 12, ContentID: "movie", MediaFolderID: 1, FilePath: "/bloem-fallback-test/other/Movie (2020)/Movie.mkv", Resolution: "2160p"}
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")
	if got := fileIDs(HideFallbackVersions([]*models.MediaFile{primary, fallback, healthy})); !slices.Equal(got, []int{12}) {
		t.Fatalf("HideFallbackVersions = %v, want the healthy primary alone [12]", got)
	}
}

// A copy in trouble beside a primary in trouble is hidden, also beside a
// healthy copy, which then stands in alone; a copy whose primary is missing
// stays even in trouble, as the item's last version.
func TestTroubledCopyHiddenBesideTroubledPrimary(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	healthyCopy := &models.MediaFile{ID: 13, ContentID: "movie", MediaFolderID: 1, FilePath: testFallbackRoot + "/Movie (2020)/Movie copy.mkv", Resolution: "1080p"}
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")
	for range 2 {
		tracker.RecordFileFailure(fallback.ID, fallback.FilePath)
	}
	if got := fileIDs(HideFallbackVersions([]*models.MediaFile{primary, fallback, healthyCopy})); !slices.Equal(got, []int{13}) {
		t.Fatalf("HideFallbackVersions = %v, want the healthy copy alone [13]", got)
	}
	missing := *primary
	missing.MissingSince = new(time.Now())
	if got := fileIDs(HideFallbackVersions([]*models.MediaFile{&missing, fallback})); !slices.Equal(got, []int{10, 11}) {
		t.Fatalf("primary missing: HideFallbackVersions = %v, want both [10 11]", got)
	}
}

// A multipart item never loses a part: a part's copy is hidden only by a
// healthy primary of the same part, and a part's primary in trouble only by
// a healthy copy of the same part.
func TestMultipartTroubleKeepsEveryPart(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	part := func(id, index int, root string) *models.MediaFile {
		return &models.MediaFile{ID: id, ContentID: "movie", MediaFolderID: 1, FilePath: root + "/Movie (2020)/Movie - part" + strconv.Itoa(index) + ".mkv",
			Resolution: "1080p", PresentationPartIndex: index, PresentationPartTotal: 2}
	}
	p1, p2 := part(10, 1, testFallbackPrimaryRoot), part(12, 2, testFallbackPrimaryRoot)
	c1, c2 := part(11, 1, testFallbackRoot), part(13, 2, testFallbackRoot)
	files := []*models.MediaFile{p1, p2, c1, c2}
	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{10, 12}) {
		t.Fatalf("healthy: HideFallbackVersions = %v, want the primaries [10 12]", got)
	}
	for range 2 {
		tracker.RecordFileFailure(p1.ID, p1.FilePath)
	}
	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{12, 11}) {
		t.Fatalf("part 1's primary in trouble: HideFallbackVersions = %v, want part 2's primary and part 1's copy [12 11]", got)
	}
}

// Trouble on a folder of a library without a fallback root hides nothing: no
// copy can stand in there, so neither the Go rule nor the SQL condition reads
// it (the condition binds only the troubled roots of libraries with a
// fallback root).
func TestTroubleOutsideFallbackLibrariesIgnored(t *testing.T) {
	tracker := useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	primary.MediaFolderID = 3
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 3, Root: testFallbackPrimaryRoot}, "test")
	if got := fileIDs(HideFallbackVersions([]*models.MediaFile{primary, fallback})); !slices.Equal(got, []int{10}) {
		t.Fatalf("HideFallbackVersions = %v, want the primary [10]", got)
	}

	for i := range 50 {
		tracker.MarkFolder(storagetrouble.Folder{LibraryID: 3, Root: "/bloem-fallback-test/course-" + strconv.Itoa(i)}, "test")
	}
	var bound []any
	condition := fallbackHiddenCondition("mf", AccessFilter{}, func(v any) int { bound = append(bound, v); return len(bound) })
	healthy := storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(healthy)
	var healthyBound []any
	healthyCondition := fallbackHiddenCondition("mf", AccessFilter{}, func(v any) int { healthyBound = append(healthyBound, v); return len(healthyBound) })
	if condition != healthyCondition || len(bound) != len(healthyBound) {
		t.Fatalf("51 troubled roots of a library without a fallback root changed the condition:\n%s\n(%d binds), want the healthy one:\n%s\n(%d binds)",
			condition, len(bound), healthyCondition, len(healthyBound))
	}
	storagetrouble.SetDefault(tracker)
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: testFallbackPrimaryRoot}, "test")
	bound = nil
	fallbackHiddenCondition("mf", AccessFilter{}, func(v any) int { bound = append(bound, v); return len(bound) })
	if rootValues := 4; len(bound) != len(healthyBound)+rootValues { // pathscope.RangeCoverageClauses binds 4 values a root
		t.Fatalf("one troubled root of the fallback library bound %d values, want the healthy %d plus that root's %d", len(bound), len(healthyBound), rootValues)
	}
}

func TestKeepFallbackOnlyItem(t *testing.T) {
	useTestFallbackRoots(t)
	_, fallback := fallbackTestFiles()
	second := &models.MediaFile{ID: 13, ContentID: "movie", MediaFolderID: 1, FilePath: testFallbackRoot + "/Movie (2020)/Movie 2160p.mkv"}
	files := []*models.MediaFile{fallback, second}

	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{11, 13}) {
		t.Fatalf("HideFallbackVersions = %v, want both fallbacks [11 13]", got)
	}
}

func TestNoRegistryNoChange(t *testing.T) {
	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	fallbackroots.SetDefault(nil)
	storagetrouble.SetDefault(nil)
	t.Cleanup(func() {
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})
	primary, fallback := fallbackTestFiles()
	files := []*models.MediaFile{primary, fallback, nil}

	got := HideFallbackVersions(files)
	if len(got) != len(files) || &got[0] != &files[0] {
		t.Fatalf("HideFallbackVersions without a registry returned a different slice: %v", got)
	}
	if got := HideFallbackVersions(nil); got != nil {
		t.Fatalf("HideFallbackVersions(nil) = %v, want nil", got)
	}
	filtered := FilterMediaFilesByAccess(files, AccessFilter{})
	if len(filtered) != len(files) || &filtered[0] != &files[0] {
		t.Fatalf("FilterMediaFilesByAccess without a registry changed the slice: %v", filtered)
	}
}

// A fallback copy must not join an edition alias family: the primary keeps
// its own key when the only other "edition" is its hidden second copy.
func TestEditionAliasesIgnoreHiddenFallback(t *testing.T) {
	probed := time.Now()
	primary, fallback := fallbackTestFiles()
	for _, file := range []*models.MediaFile{primary, fallback} {
		file.CodecVideo, file.Duration, file.FileSize, file.ProbeUpdatedAt = "h264", 6000, 4_000_000_000, &probed
	}
	primary.EditionKey, fallback.EditionKey = "extended_cut", "extended"
	files := []*models.MediaFile{primary, fallback}

	if got := ResolveEditionAliases(files, AccessFilter{}).Key("extended_cut"); got != "extended" {
		t.Fatalf("precondition: without fallback roots the keys form the extended family, got %q", got)
	}
	useTestFallbackRoots(t)
	if got := ResolveEditionAliases(files, AccessFilter{}).Key("extended_cut"); got != "extended_cut" {
		t.Fatalf("primary key aliased to %q through its hidden fallback copy", got)
	}
}

// The versions endpoint lists only the primary while it is present, and the
// fallback copy, as the item's ordinary default version, once it is missing.
func TestGetItemVersionsHidesFallbackCopy(t *testing.T) {
	f := newVersionsFixture(t)
	useTestFallbackRoots(t)
	movie := f.ids["movie"]
	primary, fallback := f.files.files[movie][0], f.files.files[movie][1]
	primary.FilePath = testFallbackPrimaryRoot + "/Movie (2020)/Movie.mkv"
	fallback.FilePath = testFallbackRoot + "/Movie (2020)/Movie.mkv"

	versions, err := f.svc.GetItemVersionsWithOptions(t.Context(), movie, AccessFilter{}, ItemVersionsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].FileID != primary.ID {
		t.Fatalf("versions = %v, want only the primary %d", versionIDs(versions), primary.ID)
	}
	detail, err := f.svc.GetItemDetail(t.Context(), movie, AccessFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Versions) != 1 || detail.Versions[0].FileID != primary.ID {
		t.Fatalf("detail versions = %v, want only the primary %d", versionIDs(detail.Versions), primary.ID)
	}

	primary.MissingSince = new(time.Now())
	versions, err = f.svc.GetItemVersionsWithOptions(t.Context(), movie, AccessFilter{}, ItemVersionsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(versions, func(v FileVersion) bool { return v.FileID == fallback.ID }) {
		t.Fatalf("versions = %v, want the fallback %d once the primary is missing", versionIDs(versions), fallback.ID)
	}
	if versions[0].FileID != fallback.ID {
		t.Fatalf("default version = %d, want the fallback %d", versions[0].FileID, fallback.ID)
	}
}

// Only a primary the viewer may play hides the copy: a viewer limited to the
// fallback's library, or reading one library's files only, still gets it.
func TestKeepFallbackWhenViewerCannotReachPrimary(t *testing.T) {
	useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	primary.MediaFolderID = 2
	files := []*models.MediaFile{primary, fallback}

	if got := fileIDs(FilterMediaFilesByAccess(files, AccessFilter{AllowedLibraryIDs: []int{1}})); !slices.Equal(got, []int{11}) {
		t.Fatalf("library-limited viewer got %v, want the fallback [11]", got)
	}
	scoped := AccessFilter{ScopeFilesToLibrary: true, PresentationLibraryID: new(1)}
	if got := fileIDs(FilterMediaFilesByAccess(files, scoped)); !slices.Equal(got, []int{11}) {
		t.Fatalf("library-scoped read got %v, want the fallback [11]", got)
	}
	if got := fileIDs(HideFallbackVersions(files)); !slices.Equal(got, []int{10}) {
		t.Fatalf("unrestricted HideFallbackVersions = %v, want the primary [10]", got)
	}
}

func versionIDs(versions []FileVersion) []int {
	ids := make([]int, 0, len(versions))
	for _, version := range versions {
		ids = append(ids, version.FileID)
	}
	return ids
}

// A quality ceiling never lets the copy stand in for a healthy primary: a 4K
// primary hides its HD copy from a viewer capped at 1080p, who then gets what
// an item with only a 4K version gives them, no version at all.
func TestHideFallbackForQualityCappedViewer(t *testing.T) {
	useTestFallbackRoots(t)
	primary, fallback := fallbackTestFiles()
	primary.Resolution = "2160p"
	files := []*models.MediaFile{primary, fallback}
	capped := AccessFilter{MaxPlaybackQuality: "1080p"}

	if got := fileIDs(FilterMediaFilesByAccess(files, capped)); len(got) != 0 {
		t.Fatalf("capped viewer got %v, want no version", got)
	}

	f := newVersionsFixture(t)
	movie := f.ids["movie"]
	copy1080, primary2160 := f.files.files[movie][0], f.files.files[movie][1]
	copy1080.FilePath = testFallbackRoot + "/Movie (2020)/Movie.mkv"
	primary2160.FilePath = testFallbackPrimaryRoot + "/Movie (2020)/Movie.mkv"
	versions, err := f.svc.GetItemVersionsWithOptions(t.Context(), movie, capped, ItemVersionsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 0 {
		t.Fatalf("capped viewer versions = %v, want none (never the copy %d)", versionIDs(versions), copy1080.ID)
	}
}
