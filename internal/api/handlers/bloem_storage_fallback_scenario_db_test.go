package handlers

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/bloemtestdb"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/playback/planstore"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/scanner"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/scantrigger"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
	"github.com/Silo-Server/silo-server/internal/userstore"
	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
)

// The storage fallback end to end: a TV library whose primary root is a
// local folder and whose fallback root (bloem.fallback_roots) holds symlinks
// into a third folder, which stands in for a FUSE mount of a second copy.
// The real scanner catalogs both roots, the real catalog lists the versions,
// and the v2 playback service (StartPlaybackV2, ApplyProgressV2) plays them,
// all against a private, migrated database.
//
// What stands in for production, and why:
//   - cmd/silo wires the storage trouble tracker (bloemStorageTroubleOptions,
//     bloemStorageFolderResolver) and the fallback roots watcher
//     (bootBloemFallbackRoots) in package main, which a test here cannot
//     import. storageScenario.installStorageTrouble and installFallbackRoots
//     wire the same parts the same way: the tracker's OnRecovered queues a
//     subtree scan with the trigger storage_recovered, the resolver maps a
//     file to the longest library path holding it, and the watcher reads the
//     setting and applies it with fallbackroots.SyncResult.
//   - The tracker probes every scenarioTrackerInterval instead of every 20
//     s. The test never sleeps: it waits on the recovery the tracker reports.
//   - The scan queue's worker scans through libraryingest, which needs more
//     wiring than this test has. runQueuedScans claims and completes each
//     queued run with the queue repository, as the worker does, and runs the
//     scanner on the run's scope.
//   - Series matching needs a metadata provider. matchSeries writes what the
//     matcher writes on a match (the series, its season and episodes, the
//     files' content_id by observed root) and links the files with the
//     scanner repository's BulkLinkEpisodesBySeries, which the matcher calls.
//   - A hung mount is the preflight stat seam blocking until the 3 s bound
//     ends, and the tracker's probe seam answering a timeout.

const (
	scenarioShow            = "Scenario Show"
	scenarioTrackerInterval = 10 * time.Millisecond
	scenarioWait            = 30 * time.Second
	scenarioRecoveredScan   = "storage_recovered"
)

func TestStorageTroubleFallsBackAndRecoversDB(t *testing.T) {
	sc := newStorageScenario(t)
	steps := []struct {
		name string
		run  func(*testing.T)
	}{
		{"scan: one version per episode", sc.stepScanned},
		{"folder trouble: the copy plays", sc.stepFolderTrouble},
		{"recovery: the primary plays again", sc.stepRecovery},
		{"copy session: back to the primary", sc.stepCopySession},
		{"missing: the copy is the version", sc.stepMissing},
		{"no fallback: 503 source_unavailable", sc.stepNoFallback},
	}
	for _, step := range steps {
		if !t.Run(step.name, step.run) {
			return
		}
	}
}

// storageScenario is the library, its folders and the services under test.
type storageScenario struct {
	pool                               *pgxpool.Pool
	library                            int
	primaryRoot, fallbackRoot, fuseDir string
	seriesID                           string
	episodes                           []string // S01E01..S01E03

	files    *scanner.FileRepository
	scanner  *scanner.Scanner
	folders  *catalog.FolderRepository
	scanRuns *scanqueue.Repository
	scans    *scanqueue.Service
	detail   *catalog.DetailService

	handler *PlaybackHandler
	store   userstore.UserStore
	caller  PlaybackCaller

	tracker   *storagetrouble.Tracker
	stat      *scenarioHang
	probe     *scenarioHang
	recovered chan scenarioRecovery
	attempts  int
}

type scenarioRecovery struct {
	folder storagetrouble.Folder
	err    error
}

func newStorageScenario(t *testing.T) *storageScenario {
	t.Helper()
	base := t.TempDir()
	id := uuid.NewString()
	sc := &storageScenario{
		pool:         storageScenarioDatabase(t),
		primaryRoot:  filepath.Join(base, "primary"),
		fallbackRoot: filepath.Join(base, "fallback"),
		fuseDir:      filepath.Join(base, "fuse"),
		seriesID:     "scenario-series-" + id,
		episodes:     []string{"scenario-ep1-" + id, "scenario-ep2-" + id, "scenario-ep3-" + id},
		stat:         &scenarioHang{},
		probe:        &scenarioHang{},
	}
	for ep := 1; ep <= 2; ep++ {
		sc.writeEpisode(t, sc.primaryRoot, ep)
		sc.writeEpisode(t, sc.fuseDir, ep)
		sc.linkFallbackEpisode(t, ep)
	}
	sc.createLibrary(t)
	sc.createViewer(t)
	sc.newPlaybackHandler()
	sc.installFallbackRoots(t)
	sc.installStorageTrouble(t)
	return sc
}

// storageScenarioDatabase creates and migrates a private database next to
// SILO_TEST_DATABASE_URL's, and drops it when the test ends. fallbackroots
// Sync owns every fallback root tracking row of its database, so it must
// not run where other packages' tests keep theirs.
func storageScenarioDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	parent := os.Getenv("SILO_TEST_DATABASE_URL")
	if parent == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(parent)
	if err != nil {
		t.Fatal(err)
	}
	if !bloemtestdb.IsTestDatabaseName(cfg.Database) {
		t.Fatalf("SILO_TEST_DATABASE_URL names %q, not a test database", cfg.Database)
	}
	name := "bloem_scenario_test_" + strings.ToLower(rand.Text())
	admin := cfg.Copy()
	admin.Database = "postgres"
	maintenance := func(statement string) error {
		conn, err := pgx.ConnectConfig(ctx, admin)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()
		_, err = conn.Exec(ctx, statement)
		return err
	}
	ident := pgx.Identifier{name}.Sanitize()
	if err := maintenance("CREATE DATABASE " + ident); err != nil {
		t.Fatalf("create scenario database: %v", err)
	}
	t.Cleanup(func() {
		if err := maintenance("DROP DATABASE " + ident + " WITH (FORCE)"); err != nil {
			t.Errorf("drop scenario database: %v", err)
		}
	})
	dsn := scenarioDSN(t, parent, name)
	if err := bloemtestdb.Prepare(ctx, dsn, bloemtestdb.Options{}); err != nil {
		t.Fatalf("prepare scenario database: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// scenarioDSN is parent with its database replaced by name.
func scenarioDSN(t *testing.T, parent, name string) string {
	t.Helper()
	if !strings.HasPrefix(parent, "postgres://") && !strings.HasPrefix(parent, "postgresql://") {
		return parent + " dbname=" + name
	}
	parsed, err := url.Parse(parent)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path, parsed.RawPath = "/"+name, ""
	query := parsed.Query()
	query.Del("dbname")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// episodePath is where episode ep of the show lives under root.
func episodePath(root string, ep int) string {
	return filepath.Join(root, scenarioShow, "Season 01", fmt.Sprintf("%s - S01E%02d.mp4", scenarioShow, ep))
}

// writeEpisode writes a small playable MP4 for episode ep under root. Each
// file's trailing bytes differ, so no two files are the same media.
func (sc *storageScenario) writeEpisode(t *testing.T, root string, ep int) {
	t.Helper()
	media, err := os.ReadFile("../../scanner/testdata/test.mp4")
	if err != nil {
		t.Fatal(err)
	}
	path := episodePath(root, ep)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(media, []byte(path)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// linkFallbackEpisode makes the fallback root's episode ep a symlink to the
// copy in the stand-in FUSE mount.
func (sc *storageScenario) linkFallbackEpisode(t *testing.T, ep int) {
	t.Helper()
	link := episodePath(sc.fallbackRoot, ep)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(episodePath(sc.fuseDir, ep), link); err != nil {
		t.Fatal(err)
	}
}

func (sc *storageScenario) exec(t *testing.T, statement string, args ...any) {
	t.Helper()
	if _, err := sc.pool.Exec(context.Background(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

// createLibrary creates the TV library with the primary root as its one
// admin path, and the repositories and scanner over the database.
func (sc *storageScenario) createLibrary(t *testing.T) {
	t.Helper()
	if err := sc.pool.QueryRow(context.Background(), `INSERT INTO media_folders (type, name, enabled) VALUES ('series', 'Scenario TV', true) RETURNING id`).Scan(&sc.library); err != nil {
		t.Fatal(err)
	}
	sc.exec(t, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, sc.library, sc.primaryRoot)
	sc.files = scanner.NewFileRepository(sc.pool)
	sc.scanner = scanner.NewScanner(sc.files, requireScenarioFFprobe(t), nil, 1, false, 0)
	sc.folders = catalog.NewFolderRepository(sc.pool)
	sc.scanRuns = scanqueue.NewRepository(sc.pool)
	sc.scans = scanqueue.NewService(sc.scanRuns, sc.folders, nil, nil, context.Background(), 1, 1)
	items, episodes := catalog.NewItemRepository(sc.pool), catalog.NewEpisodeRepository(sc.pool)
	sc.detail = catalog.NewDetailService(items, episodes, catalog.NewSeasonRepository(sc.pool), nil, sc.files)
}

func requireScenarioFFprobe(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe required")
	}
	return path
}

// createViewer creates the viewer's account and profile.
func (sc *storageScenario) createViewer(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	var userID int
	if err := sc.pool.QueryRow(ctx, `INSERT INTO users (username, role) VALUES ('scenario-viewer', 'user') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	store, err := pgstore.NewPostgresProvider(sc.pool).ForUser(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	profileID := uuid.NewString()
	if err := store.CreateProfile(ctx, userstore.Profile{ID: profileID, Name: "Scenario viewer"}); err != nil {
		t.Fatal(err)
	}
	sc.store = store
	sc.caller = PlaybackCaller{UserID: userID, ProfileID: profileID, InstallationID: serviceInstallation}
}

// requestContext is the viewer's request context after the API's
// authentication and viewer access middleware.
func (sc *storageScenario) requestContext() context.Context {
	userID := sc.caller.UserID
	ctx := middleware.SetClaims(context.Background(), &auth.Claims{UserID: userID, Role: "user", TokenType: auth.TokenTypeAccess})
	ctx = access.SetScope(ctx, access.Scope{UserID: userID})
	return middleware.SetProfileID(ctx, sc.caller.ProfileID)
}

// newPlaybackHandler wires the playback handler to the database as the
// router does: the scanner repository resolves files, lists versions and
// marks missing ones, the catalog checks access, and the plan and user
// stores are Postgres.
func (sc *storageScenario) newPlaybackHandler() {
	h := newKeyedPlaybackHandler(playback.NewSessionManager(0, 0), sc.files)
	h.ItemAccess = catalog.NewItemRepository(sc.pool)
	h.EpisodeLookup = catalog.NewEpisodeRepository(sc.pool)
	h.FileVersionFetcher = sc.files
	h.MissingMarker = sc.files
	h.PlanStoreV3 = planstore.NewPostgres(sc.pool)
	h.StoreProvider = pgstore.NewPostgresProvider(sc.pool)
	h.SettingsRepo = &mutablePlaybackSettingsV3{values: map[string]string{}}
	h.InstallationID = serviceInstallation
	sc.handler = h
}

// installFallbackRoots saves bloem.fallback_roots and applies it as
// cmd/silo's bootBloemFallbackRoots does: the watcher reads the setting,
// Sync registers the root as a library path, the registry takes what Sync
// accepted, and a subtree scan of the added root is queued.
func (sc *storageScenario) installFallbackRoots(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	settings := serversettings.NewServerSettingsRepo(sc.pool)
	setting := fmt.Sprintf(`[{"library_id": %d, "path": %q}]`, sc.library, sc.fallbackRoot)
	if err := settings.Set(ctx, fallbackroots.SettingKey, setting); err != nil {
		t.Fatal(err)
	}
	previous := fallbackroots.Default()
	registry := fallbackroots.NewRegistry(nil)
	fallbackroots.SetDefault(registry)
	t.Cleanup(func() { fallbackroots.SetDefault(previous) })
	var applyErr error
	watcher := fallbackroots.NewWatcher(fallbackroots.WatchOptions{
		Read: func(ctx context.Context) (string, error) { return settings.Get(ctx, fallbackroots.SettingKey) },
		Apply: func(ctx context.Context, roots []fallbackroots.Root) error {
			report, err := fallbackroots.SyncResult(ctx, sc.pool, roots)
			if err != nil {
				applyErr = err
				return err
			}
			registry.Set(report.Fallback())
			for _, root := range report.Added {
				if _, err := sc.scans.EnqueueScan(ctx, root.LibraryID, scanqueue.ModeSubtree, root.Path, "fallback_root_added"); err != nil {
					applyErr = err
				}
			}
			return nil
		},
	})
	watcher.Refresh(ctx)
	if applyErr != nil {
		t.Fatalf("apply %s: %v", fallbackroots.SettingKey, applyErr)
	}
	if !registry.IsFallback(episodePath(sc.fallbackRoot, 1)) || registry.IsFallback(episodePath(sc.primaryRoot, 1)) {
		t.Fatalf("fallback registry roots = %+v, want only %s", registry.Roots(), sc.fallbackRoot)
	}
}

// installStorageTrouble installs the tracker, the folder resolver and the
// preflight stat seam, and runs the tracker's recovery probes, as cmd/silo's
// startBloemStorageTrouble does.
func (sc *storageScenario) installStorageTrouble(t *testing.T) {
	t.Helper()
	previousStat, previousTracker := playbackPreflightStat, storagetrouble.Default()
	playbackPreflightStat = sc.stat.stat
	sc.recovered = make(chan scenarioRecovery, 8)
	sc.tracker = storagetrouble.New(storagetrouble.Options{
		Interval: scenarioTrackerInterval,
		Probe:    sc.probe.probe,
		OnRecovered: func(e storagetrouble.Entry) {
			f := storagetrouble.Folder{LibraryID: e.LibraryID, Root: e.Root}
			go func() {
				_, err := sc.scans.EnqueueScan(context.Background(), f.LibraryID, scanqueue.ModeSubtree, f.Root, scenarioRecoveredScan)
				sc.recovered <- scenarioRecovery{folder: f, err: err}
			}()
		},
	})
	storagetrouble.SetDefault(sc.tracker)
	SetStorageFolderResolver(scenarioFolderResolver{folders: sc.folders})
	SetPlaybackFileLookup(sc.files)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		sc.tracker.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
		bloemStorageTrouble.wait()
		SetStorageFolderResolver(nil)
		SetPlaybackFileLookup(nil)
		storagetrouble.SetDefault(previousTracker)
		playbackPreflightStat = previousStat
	})
}

// scenarioFolderResolver is cmd/silo's bloemStorageFolderResolver: the
// longest of the library's paths that holds each file.
type scenarioFolderResolver struct {
	folders *catalog.FolderRepository
}

func (r scenarioFolderResolver) ResolveStorageFolders(ctx context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
	folder, err := r.folders.GetByID(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	out := make([]storagetrouble.Folder, len(paths))
	for i, p := range paths {
		if root, err := scantrigger.LongestMatchingRoot(p, folder.Paths); err == nil && root != "" {
			out[i] = storagetrouble.Folder{LibraryID: libraryID, Root: root}
		}
	}
	return out, nil
}

// scenarioHang makes one folder's storage hang: the preflight stat of a file
// under it blocks until its deadline, and the tracker's probe of it times
// out. Everything else reaches the real file system.
type scenarioHang struct {
	mu    sync.Mutex
	root  string
	calls int // stats and probes that reached the hung folder
}

func (h *scenarioHang) hang(root string) {
	h.mu.Lock()
	h.root = root
	h.mu.Unlock()
}

func (h *scenarioHang) heal() { h.hang("") }

// hung reports whether path is under the hung folder, and counts the call.
func (h *scenarioHang) hung(path string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.root == "" || (path != h.root && !strings.HasPrefix(path, h.root+string(filepath.Separator))) {
		return false
	}
	h.calls++
	return true
}

func (h *scenarioHang) callCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

func (h *scenarioHang) stat(ctx context.Context, name string) (os.FileInfo, error) {
	if h.hung(name) {
		<-ctx.Done()
		return nil, &os.PathError{Op: "stat", Path: name, Err: ctx.Err()}
	}
	return fspath.StatContext(ctx, name)
}

func (h *scenarioHang) probe(ctx context.Context, root string) rootcheck.Result {
	if h.hung(root) {
		return rootcheck.Result{ErrorCode: rootcheck.ErrCodeTimeout, ErrorMessage: "probe timed out"}
	}
	return rootcheck.ProbeWithTimeout(ctx, root, rootcheck.DefaultProbeTimeout)
}

// awaitRecovery waits until the tracker reports root recovered and its
// rescan was queued.
func (sc *storageScenario) awaitRecovery(t *testing.T, root string) {
	t.Helper()
	select {
	case recovery := <-sc.recovered:
		if recovery.err != nil {
			t.Fatalf("queue the rescan of the recovered folder: %v", recovery.err)
		}
		if recovery.folder != (storagetrouble.Folder{LibraryID: sc.library, Root: root}) {
			t.Fatalf("recovered folder = %+v, want library %d root %s", recovery.folder, sc.library, root)
		}
	case <-time.After(scenarioWait):
		t.Fatalf("folder %s did not recover; in trouble: %+v", root, sc.tracker.Snapshot())
	}
	if troubled := sc.tracker.Snapshot(); len(troubled) != 0 {
		t.Fatalf("folders in trouble after the recovery = %+v, want none", troubled)
	}
}

// requireRecoveryScanQueued checks the queue holds the subtree scan of root
// the recovery asked for.
func (sc *storageScenario) requireRecoveryScanQueued(t *testing.T, root string) {
	t.Helper()
	run, err := sc.scanRuns.GetActiveByScope(context.Background(), sc.library, scanqueue.ModeSubtree, root)
	if err != nil {
		t.Fatalf("queued scan of %s: %v", root, err)
	}
	if run.Trigger != scenarioRecoveredScan || run.Status != scanqueue.StatusAccepted {
		t.Fatalf("queued scan of %s = trigger %q status %q, want %q accepted", root, run.Trigger, run.Status, scenarioRecoveredScan)
	}
}

// runQueuedScans runs every queued scan as the queue's worker does: it
// claims the run, scans its scope, and completes it.
func (sc *storageScenario) runQueuedScans(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for {
		run, err := sc.scanRuns.ClaimNextAccepted(ctx, 1, 1)
		if errors.Is(err, scanqueue.ErrScanRunNotFound) || (err == nil && run == nil) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		folder, err := sc.folders.GetByID(ctx, run.MediaFolderID)
		if err != nil {
			t.Fatal(err)
		}
		var result *scanner.ScanResult
		if run.Mode == scanqueue.ModeSubtree {
			result, err = sc.scanner.ScanSubtree(ctx, folder, run.Path)
		} else {
			result, err = sc.scanner.ScanFolder(ctx, folder)
		}
		if err != nil || result.Errors != 0 {
			t.Fatalf("scan %s %s (%s): %v (%+v)", run.Mode, run.Path, run.Trigger, err, result)
		}
		if _, err := sc.scanRuns.Complete(ctx, run.ID, run.StartedAt, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// matchSeries does what the series matcher does on a match: the series, its
// season and three episodes, the content_id of every file under the show's
// folder in each root, and the episode links.
func (sc *storageScenario) matchSeries(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	sc.exec(t, `INSERT INTO media_items (content_id, type, title, status, genres) VALUES ($1, 'series', $2, 'matched', '{}')
		ON CONFLICT (content_id) DO NOTHING`, sc.seriesID, scenarioShow)
	season := sc.seriesID + "-s1"
	if err := catalog.NewSeasonRepository(sc.pool).Upsert(ctx, &models.Season{ContentID: season, SeriesID: sc.seriesID, SeasonNumber: 1, Title: "Season 1", DefaultMetadataLanguage: "en"}); err != nil {
		t.Fatal(err)
	}
	episodes := catalog.NewEpisodeRepository(sc.pool)
	for i, id := range sc.episodes {
		episode := &models.Episode{ContentID: id, SeriesID: sc.seriesID, SeasonID: season, SeasonNumber: 1, EpisodeNumber: i + 1,
			Title: fmt.Sprintf("Episode %d", i+1), DefaultMetadataLanguage: "en"}
		if err := episodes.Upsert(ctx, episode); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{sc.primaryRoot, sc.fallbackRoot} {
		if _, _, err := sc.files.UpdateContentIDByObservedRootPath(ctx, sc.library, filepath.Join(root, scenarioShow), sc.seriesID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sc.files.BulkLinkEpisodesBySeries(ctx, sc.seriesID); err != nil {
		t.Fatal(err)
	}
}

// fileID is the catalog ID of episode ep's file under root.
func (sc *storageScenario) fileID(t *testing.T, root string, ep int) int {
	t.Helper()
	var id int
	var episode *string
	if err := sc.pool.QueryRow(context.Background(), `SELECT id, episode_id FROM media_files WHERE file_path = $1`, episodePath(root, ep)).Scan(&id, &episode); err != nil {
		t.Fatalf("file of episode %d under %s: %v", ep, root, err)
	}
	if episode == nil || *episode != sc.episodes[ep-1] {
		t.Fatalf("file %d is linked to episode %v, want %s", id, episode, sc.episodes[ep-1])
	}
	return id
}

func (sc *storageScenario) missing(t *testing.T, fileID int) bool {
	t.Helper()
	var missing bool
	if err := sc.pool.QueryRow(context.Background(), `SELECT missing_since IS NOT NULL FROM media_files WHERE id = $1`, fileID).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	return missing
}

// episodePageVersions lists the versions the series page shows for episode
// ep, default first (catalog.DetailService.GetEpisodeDetailsForSeries).
// Without a version the episode is not on the page, and the result is nil.
func (sc *storageScenario) episodePageVersions(t *testing.T, ep int, filter catalog.AccessFilter) []int {
	t.Helper()
	id := sc.episodes[ep-1]
	details, err := sc.detail.GetEpisodeDetailsForSeries(context.Background(), sc.seriesID, []string{id}, filter)
	if err != nil {
		t.Fatal(err)
	}
	detail := details[id]
	if detail == nil {
		return nil
	}
	ids := make([]int, 0, len(detail.Versions))
	for _, version := range detail.Versions {
		ids = append(ids, version.FileID)
	}
	return ids
}

// itemVersions lists the versions endpoint's answer for episode ep.
func (sc *storageScenario) itemVersions(t *testing.T, ep int) []int {
	t.Helper()
	versions, err := sc.detail.GetItemVersionsWithOptions(context.Background(), sc.episodes[ep-1], catalog.AccessFilter{}, catalog.ItemVersionsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int, 0, len(versions))
	for _, version := range versions {
		ids = append(ids, version.FileID)
	}
	return ids
}

// versionCount counts episode ep's versions as the Jellyfin item list's
// MediaSourceCount does: its present files that pass catalog.MediaFileAccessSQL.
func (sc *storageScenario) versionCount(t *testing.T, ep int) int {
	t.Helper()
	conditions, args := catalog.MediaFileAccessSQL("mf", catalog.AccessFilter{}, []any{[]string{sc.episodes[ep-1]}})
	conditions = append([]string{"mf.episode_id = ANY($1)", "mf.missing_since IS NULL"}, conditions...)
	var count int
	if err := sc.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM media_files mf WHERE `+strings.Join(conditions, " AND "), args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// requireOneVersion checks every view of episode ep's versions shows want
// alone.
func (sc *storageScenario) requireOneVersion(t *testing.T, ep, want int) {
	t.Helper()
	if got := sc.episodePageVersions(t, ep, catalog.AccessFilter{}); !slices.Equal(got, []int{want}) {
		t.Fatalf("episode %d page versions = %v, want only file %d", ep, got, want)
	}
	if got := sc.itemVersions(t, ep); !slices.Equal(got, []int{want}) {
		t.Fatalf("episode %d versions = %v, want only file %d", ep, got, want)
	}
	if got := sc.versionCount(t, ep); got != 1 {
		t.Fatalf("episode %d version count = %d, want 1", ep, got)
	}
}

// start is the viewer's v2 playback start of fileID (POST
// /api/v2/playback/start), and waits for its side effects.
func (sc *storageScenario) start(fileID int) (playback.DecisionResponseV3, error) {
	sc.attempts++
	request := v3HandlerStartRequest()
	request.FileID = fileID
	request.ProfileID = sc.caller.ProfileID
	request.PlaybackAttemptID = fmt.Sprintf("storage-scenario-%04d", sc.attempts)
	response, err := sc.handler.StartPlaybackV2(sc.requestContext(), sc.caller, request)
	if err == nil && response.SessionID != "" {
		sc.handler.waitForPlaybackStartSideEffectsV3(context.Background(), response.SessionID)
	}
	return response, err
}

// replanAfterFailure is the client's failure replan of the session started
// as started by the scenario's attempt-th start.
func (sc *storageScenario) replanAfterFailure(t *testing.T, started playback.DecisionResponseV3, attempt int) playback.DecisionResponseV3 {
	t.Helper()
	replan := failureReplanV3(started, fmt.Sprintf("storage-scenario-replan-%04d", attempt))
	replan.PlaybackAttemptID = fmt.Sprintf("storage-scenario-%04d", attempt)
	body, err := json.Marshal(replan)
	if err != nil {
		t.Fatal(err)
	}
	response, err := sc.handler.ReplanPlaybackV2(sc.requestContext(), sc.caller, started.SessionID, PlaybackReplanCommand{Request: replan, Digest: ReplanDigestV3(body)})
	if err != nil {
		t.Fatalf("replan: %v", err)
	}
	return response
}

// requireStartPlays starts fileID and checks the decision plays want.
func (sc *storageScenario) requireStartPlays(t *testing.T, fileID, want int) playback.DecisionResponseV3 {
	t.Helper()
	response, err := sc.start(fileID)
	if err != nil {
		t.Fatalf("start file %d: %v", fileID, err)
	}
	requireEffectiveFile(t, response, want)
	if response.PlaybackPlan.RequestedMediaFileID != fileID {
		t.Fatalf("requested file = %d, want %d", response.PlaybackPlan.RequestedMediaFileID, fileID)
	}
	return response
}

func requireSourceUnavailable(t *testing.T, err error) {
	t.Helper()
	var op *PlaybackOperationError
	if !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable || op.Code != PlaybackCodeSourceUnavailable || op.RetryAfter != playbackSourceRetryAfterSeconds {
		t.Fatalf("start error = %#v, want 503 %s with Retry-After %d", err, PlaybackCodeSourceUnavailable, playbackSourceRetryAfterSeconds)
	}
}

// requireFolderInTrouble checks the tracker holds the primary root for the
// given reason.
func (sc *storageScenario) requireFolderInTrouble(t *testing.T, reason string) {
	t.Helper()
	bloemStorageTrouble.wait()
	entry, ok := sc.tracker.FolderInTrouble(episodePath(sc.primaryRoot, 1))
	if !ok || entry.Root != sc.primaryRoot || entry.LibraryID != sc.library || entry.Reason != reason {
		t.Fatalf("primary folder trouble = %+v (%v), want root %s of library %d for %q", entry, ok, sc.primaryRoot, sc.library, reason)
	}
}

// preference is the viewer's saved version preference for the series, nil
// when none is saved. A series row records the version's quality, not a
// file (persistSeriesPlaybackPreference).
func (sc *storageScenario) preference(t *testing.T) *userstore.SeriesPlaybackPreference {
	t.Helper()
	pref, err := sc.store.GetSeriesPlaybackPreference(context.Background(), sc.caller.ProfileID, sc.seriesID)
	if err != nil {
		t.Fatal(err)
	}
	return pref
}

// Step 1: both roots are scanned and the series matched. Each episode shows
// its primary as its one version, and a start plays the primary.
func (sc *storageScenario) stepScanned(t *testing.T) {
	ctx := context.Background()
	if _, err := sc.scans.EnqueueLibraryScan(ctx, sc.library, "scenario"); err != nil {
		t.Fatal(err)
	}
	sc.runQueuedScans(t)
	sc.matchSeries(t)
	// The scan after a match records the series' library membership.
	if _, err := sc.scans.EnqueueLibraryScan(ctx, sc.library, "scenario"); err != nil {
		t.Fatal(err)
	}
	sc.runQueuedScans(t)
	for ep := 1; ep <= 2; ep++ {
		sc.fileID(t, sc.fallbackRoot, ep) // the copy is cataloged
		sc.requireOneVersion(t, ep, sc.fileID(t, sc.primaryRoot, ep))
	}
	primary := sc.fileID(t, sc.primaryRoot, 1)
	sc.requireStartPlays(t, primary, primary)
	if pref := sc.preference(t); pref == nil || pref.Resolution == "" {
		t.Fatalf("a start of the primary saved preference %+v, want its quality", pref)
	}
}

// Step 2: the primary folder's storage hangs. The start's stat times out,
// the folder goes into trouble, and the start plays the copy, which is now
// the episode's one version. The copy is never saved as the preference, and
// progress lands on the episode.
func (sc *storageScenario) stepFolderTrouble(t *testing.T) {
	primary, copyID := sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.fallbackRoot, 1)
	// The copy may only play in the primary's place: its start saves no
	// preference, so the one the primary's start saved is cleared first.
	if err := sc.store.DeleteSeriesPlaybackPreference(context.Background(), sc.caller.ProfileID, sc.seriesID); err != nil {
		t.Fatal(err)
	}
	sc.stat.hang(sc.primaryRoot)
	sc.probe.hang(sc.primaryRoot)

	response := sc.requireStartPlays(t, primary, copyID)
	sc.requireFolderInTrouble(t, "stat_timeout")
	// The copy stands in for the primary that cannot play: one version.
	sc.requireOneVersion(t, 1, copyID)

	// The test media is one second long.
	if _, err := sc.handler.ApplyProgressV2(sc.requestContext(), sc.caller, response.SessionID, PlaybackProgressCommand{Sequence: 1, Position: 0.25}); err != nil {
		t.Fatalf("progress: %v", err)
	}
	progress, err := sc.store.GetProgress(context.Background(), sc.caller.ProfileID, sc.episodes[0])
	if err != nil || progress == nil || progress.PositionSeconds != 0.25 || progress.Completed {
		t.Fatalf("episode progress = %+v (%v), want 0.25 s on episode %s", progress, err, sc.episodes[0])
	}
	if progress.LastFileID == nil || *progress.LastFileID != primary {
		t.Fatalf("progress names file %v, want the requested primary %d", progress.LastFileID, primary)
	}
	if pref := sc.preference(t); pref != nil {
		t.Fatalf("the copy's start saved preference %+v, want none", pref)
	}
}

// Step 3: the folder answers again. The tracker clears it and queues its
// rescan, and the next start plays the primary, also when it names the copy
// (a page loaded during the trouble, a cached ID): the copy is no version
// while the primary plays, and its storage is never read.
func (sc *storageScenario) stepRecovery(t *testing.T) {
	primary, copyID := sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.fallbackRoot, 1)
	sc.stat.heal()
	sc.probe.heal()
	sc.awaitRecovery(t, sc.primaryRoot)
	sc.requireRecoveryScanQueued(t, sc.primaryRoot)
	sc.runQueuedScans(t)

	sc.requireStartPlays(t, primary, primary)
	sc.requireOneVersion(t, 1, primary)
	if pref := sc.preference(t); pref == nil {
		t.Fatal("the primary's start after the recovery saved no preference")
	}

	sc.stat.hang(sc.fallbackRoot)
	stats := sc.stat.callCount()
	sc.requireStartPlays(t, copyID, primary)
	if got := sc.stat.callCount(); got != stats {
		t.Fatalf("a start of the copy with the primary healthy ran %d stats on the copy, want none", got-stats)
	}
	sc.stat.heal()
	sc.requireOneVersion(t, 1, primary)
}

// Step 4: a session that started the copy itself, the one version while the
// primary's folder was in trouble, returns to the primary once that plays
// again: here when the copy's storage fails while the primary is healthy.
func (sc *storageScenario) stepCopySession(t *testing.T) {
	primary, copyID := sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.fallbackRoot, 1)
	sc.stat.hang(sc.primaryRoot)
	sc.probe.hang(sc.primaryRoot)
	started := sc.requireStartPlays(t, copyID, copyID)
	attempt := sc.attempts
	sc.requireFolderInTrouble(t, "stat_timeout")

	sc.stat.heal()
	sc.probe.heal()
	sc.awaitRecovery(t, sc.primaryRoot)
	sc.runQueuedScans(t)

	// The copy's storage fails, and stays failed while the session replans.
	sc.probe.hang(sc.fallbackRoot)
	sc.tracker.MarkFolder(storagetrouble.Folder{LibraryID: sc.library, Root: sc.fallbackRoot}, "eio")
	replanned := sc.replanAfterFailure(t, started, attempt)
	requireEffectiveFile(t, replanned, primary)
	if replanned.PlaybackPlan.RequestedMediaFileID != copyID {
		t.Fatalf("requested file = %d, want the copy %d the session asked for", replanned.PlaybackPlan.RequestedMediaFileID, copyID)
	}
	sc.probe.heal()
	sc.awaitRecovery(t, sc.fallbackRoot)
	sc.runQueuedScans(t)
	sc.requireOneVersion(t, 1, primary)
}

// Step 5: the primary root is emptied, as a lost mount leaves it. The
// preflight marks the primary missing, as Silo does; the episode stays in
// its library with the copy as its version, and plays it. Once the files are
// back, the recovery rescan restores the primary as the default and hides
// the copy again.
func (sc *storageScenario) stepMissing(t *testing.T) {
	primary, copyID := sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.fallbackRoot, 1)
	if err := os.RemoveAll(filepath.Join(sc.primaryRoot, scenarioShow)); err != nil {
		t.Fatal(err)
	}
	sc.requireStartPlays(t, primary, copyID)
	if !sc.missing(t, primary) {
		t.Fatal("the preflight did not mark the gone primary missing")
	}
	sc.requireFolderInTrouble(t, "empty_root")
	library := sc.library
	inLibrary := catalog.AccessFilter{PresentationLibraryID: &library, ScopeFilesToLibrary: true}
	if got := sc.episodePageVersions(t, 1, inLibrary); !slices.Equal(got, []int{copyID}) {
		t.Fatalf("library %d episode page versions = %v, want the copy %d", library, got, copyID)
	}
	if got := sc.versionCount(t, 1); got != 1 {
		t.Fatalf("version count with the primary missing = %d, want the copy alone", got)
	}
	// A start by the missing primary's ID (continue watching, a deep link)
	// plays the copy, and so does a start of the page's version.
	sc.requireStartPlays(t, primary, copyID)
	sc.requireStartPlays(t, copyID, copyID)

	for ep := 1; ep <= 2; ep++ {
		sc.writeEpisode(t, sc.primaryRoot, ep)
	}
	sc.awaitRecovery(t, sc.primaryRoot)
	sc.requireRecoveryScanQueued(t, sc.primaryRoot)
	sc.runQueuedScans(t)
	if sc.missing(t, primary) {
		t.Fatal("the rescan left the restored primary missing")
	}
	sc.requireOneVersion(t, 1, primary)
	sc.requireStartPlays(t, primary, primary)
}

// Step 6: an episode whose only file is under a folder in trouble answers
// the retryable 503, and once the folder is in trouble, the next start does
// not touch the storage.
func (sc *storageScenario) stepNoFallback(t *testing.T) {
	ctx := context.Background()
	sc.writeEpisode(t, sc.primaryRoot, 3)
	if _, err := sc.scans.EnqueueScan(ctx, sc.library, scanqueue.ModeSubtree, sc.primaryRoot, "scenario"); err != nil {
		t.Fatal(err)
	}
	sc.runQueuedScans(t)
	sc.matchSeries(t)
	only := sc.fileID(t, sc.primaryRoot, 3)
	sc.requireOneVersion(t, 3, only)

	sc.stat.hang(sc.primaryRoot)
	sc.probe.hang(sc.primaryRoot)
	_, err := sc.start(only)
	requireSourceUnavailable(t, err)
	sc.requireFolderInTrouble(t, "stat_timeout")
	if sc.missing(t, only) {
		t.Fatal("an unavailable file was marked missing")
	}

	stats := sc.stat.callCount()
	_, err = sc.start(only)
	requireSourceUnavailable(t, err)
	if got := sc.stat.callCount(); got != stats {
		t.Fatalf("a start under a folder in trouble ran %d stats on it, want none", got-stats)
	}
}
