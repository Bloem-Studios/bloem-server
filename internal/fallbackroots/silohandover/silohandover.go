// Package silohandover keeps fallback copies away from stock Silo when a
// switchable database changes hands (docs/architecture/
// silo-backend-switching.md). Stock Silo knows nothing of fallback roots: a
// fallback root that is a library path would be scanned, and every file under
// it listed as an ordinary version anyone can pick. Handover is the fallback
// roots' tenancy.SiloHandover:
//
//   - PrepareForSilo removes the library paths Sync added
//     (fallbackroots.WithdrawForSilo), then deletes the files under them, and
//     under retired roots, through the scanner's own delete
//     (scanner.FileRepository.DeleteByIDs), so the rows that hang off a file go
//     with it. Items and memberships stay: watch progress is keyed by item.
//   - ResumeAfterSilo, when a root was withdrawn, runs fallbackroots.Sync with
//     the setting, which adds the roots back, and queues a scan of each.
package silohandover

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/scanner"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/serversettings"
)

// deleteBatch bounds one delete statement; each file row fires its triggers.
const deleteBatch = 1000

// listedItems bounds the fallback-only titles prepare prints.
const listedItems = 50

// Options are the operator's answers to what prepare would otherwise refuse.
type Options struct {
	// Logf reports what the handover did; nil logs through slog.
	Logf func(format string, args ...any)
	// AcceptFallbackOnlyItems lets prepare delete the last present file of
	// movies and episodes that only have a fallback copy
	// (fallbackroots.FallbackOnlyItems): stock Silo's first library scan then
	// removes them.
	AcceptFallbackOnlyItems bool
	// AllowRunningNodes lets prepare run while a node has a recent heartbeat
	// (fallbackroots.RunningNodesWindow). A running Bloem node adds the
	// withdrawn roots back within seconds.
	AllowRunningNodes bool
}

// Handover is the fallback roots' step in a switch to stock Silo and back.
type Handover struct {
	pool     *pgxpool.Pool
	files    *scanner.FileRepository
	scans    *scanqueue.Repository
	settings *serversettings.ServerSettingsRepo
	logf     func(format string, args ...any)
	opts     Options
}

// New returns the handover for pool.
func New(pool *pgxpool.Pool, opts Options) *Handover {
	logf := opts.Logf
	if logf == nil {
		logf = func(format string, args ...any) {
			slog.Info("fallback roots handover for Silo", "component", "fallbackroots", "detail", fmt.Sprintf(format, args...))
		}
	}
	return &Handover{
		pool:     pool,
		files:    scanner.NewFileRepository(pool),
		scans:    scanqueue.NewRepository(pool),
		settings: serversettings.NewServerSettingsRepo(pool),
		logf:     logf,
		opts:     opts,
	}
}

// CheckPrepareForSilo refuses a prepare that has fallback work to do while a
// node is running (unless Options.AllowRunningNodes), or that would leave a
// movie or episode with no present file (unless
// Options.AcceptFallbackOnlyItems). It lists those items either way. With
// no fallback work it allows everything.
func (h *Handover) CheckPrepareForSilo(ctx context.Context) error {
	status, err := fallbackroots.ReadSiloStatus(ctx, h.pool)
	if err != nil {
		return err
	}
	if !status.Pending() {
		return nil
	}
	var refused []error
	if status.RunningNodes > 0 && !h.opts.AllowRunningNodes {
		refused = append(refused, fmt.Errorf(
			"%d node(s) sent a heartbeat in the last %s: a running Bloem node adds the fallback roots back within seconds; "+
				"stop every node first (one that crashed counts until its heartbeat is that old), or pass -allow-running-nodes",
			status.RunningNodes, fallbackroots.RunningNodesWindow))
	}
	var items []fallbackroots.FallbackOnlyItem
	if status.FallbackOnly > 0 {
		if items, err = fallbackroots.FallbackOnlyItems(ctx, h.pool); err != nil {
			return err
		}
	}
	if len(items) > 0 {
		h.logf("%d movies or episodes have only a fallback copy in their library:", len(items))
		for i, it := range items {
			if i == listedItems {
				h.logf("  ... and %d more", len(items)-listedItems)
				break
			}
			h.logf("  %s (library %d)", it.Title, it.LibraryID)
		}
		if !h.opts.AcceptFallbackOnlyItems {
			refused = append(refused, fmt.Errorf(
				"%d movies or episodes have only a fallback copy in their library: stock Silo's first library scan removes them, "+
					"and deletes an item no library holds with its collection entries; pass -accept-fallback-only-items to go ahead",
				len(items)))
		}
	}
	return errors.Join(refused...)
}

// PrepareForSilo withdraws the fallback roots Sync added and drops the
// catalog's files under them, and under retired roots: the files the
// scanner's next library scan would drop as outside the library's paths
// (ListIDsOutsideRoots), limited to fallback roots, deleted as it deletes
// them. An admin's path stays, with its files. Running it again is safe.
func (h *Handover) PrepareForSilo(ctx context.Context) error {
	withdrawn, err := fallbackroots.WithdrawForSilo(ctx, h.pool)
	if err != nil {
		return err
	}
	byLibrary, err := fallbackroots.FilesToWithdraw(ctx, h.pool)
	if err != nil {
		return err
	}
	deleted := 0
	for library, candidates := range byLibrary {
		n, err := h.deleteOutsideRoots(ctx, library, candidates)
		deleted += n
		if err != nil {
			return err
		}
	}
	if len(withdrawn) > 0 || deleted > 0 {
		h.logf("fallback roots withdrawn for Silo: %d library paths removed, %d fallback files removed from the catalog", len(withdrawn), deleted)
	}
	return nil
}

// deleteOutsideRoots deletes those of candidates that lie outside every
// library path of library.
func (h *Handover) deleteOutsideRoots(ctx context.Context, library int, candidates []int) (int, error) {
	var roots []string
	if err := h.pool.QueryRow(ctx, `
		SELECT COALESCE(array_agg(path ORDER BY path), '{}') FROM media_folder_paths WHERE media_folder_id = $1`,
		library).Scan(&roots); err != nil {
		return 0, fmt.Errorf("read library %d paths: %w", library, err)
	}
	outside, err := h.files.ListIDsOutsideRoots(ctx, library, roots)
	if err != nil {
		return 0, err
	}
	stale := make(map[int]bool, len(outside))
	for _, id := range outside {
		stale[id] = true
	}
	ids := make([]int, 0, len(candidates))
	for _, id := range candidates {
		if stale[id] {
			ids = append(ids, id)
		}
	}
	deleted := 0
	for start := 0; start < len(ids); start += deleteBatch {
		n, err := h.files.DeleteByIDs(ctx, ids[start:min(start+deleteBatch, len(ids))])
		deleted += n
		if err != nil {
			return deleted, fmt.Errorf("delete fallback files of library %d: %w", library, err)
		}
	}
	return deleted, nil
}

// ResumeAfterSilo, when a fallback root Sync added is no library path
// (fallbackroots.WithdrawnRoots, which reads no files: Bloem resumes at every
// start), syncs the setting: the configured roots become library paths
// again, and a scan of each is queued (a library scan for a library that
// lost a root).
// With nothing withdrawn it does nothing; Bloem's own following of the
// setting (cmd/silo/bloem_fallback_roots.go) does the rest.
func (h *Handover) ResumeAfterSilo(ctx context.Context) error {
	withdrawn, err := fallbackroots.WithdrawnRoots(ctx, h.pool)
	if err != nil {
		return err
	}
	if withdrawn == 0 {
		return nil
	}
	raw, err := h.settings.Get(ctx, fallbackroots.SettingKey)
	if err != nil {
		return fmt.Errorf("read %s: %w", fallbackroots.SettingKey, err)
	}
	roots, err := fallbackroots.Parse(raw)
	if err != nil {
		return err
	}
	report, syncErr := fallbackroots.SyncResult(ctx, h.pool, roots)
	if syncErr != nil && !errors.Is(syncErr, fallbackroots.ErrRootRejected) {
		return syncErr
	}
	if reg := fallbackroots.Default(); reg != nil {
		reg.Set(report.Fallback())
	}
	var failed []error
	for _, root := range report.Added {
		if _, _, err := h.scans.Create(ctx, scanqueue.CreateInput{
			LibraryID: root.LibraryID, Mode: scanqueue.ModeSubtree, Path: root.Path, Trigger: "fallback_root_added",
		}); err != nil {
			failed = append(failed, fmt.Errorf("queue a scan of fallback root %s: %w", root.Path, err))
		}
	}
	rescanned := map[int]bool{}
	for _, root := range report.Removed {
		if rescanned[root.LibraryID] {
			continue
		}
		rescanned[root.LibraryID] = true
		if _, _, err := h.scans.Create(ctx, scanqueue.CreateInput{
			LibraryID: root.LibraryID, Mode: scanqueue.ModeLibrary, Trigger: "fallback_root_removed",
		}); err != nil {
			failed = append(failed, fmt.Errorf("queue a scan of library %d: %w", root.LibraryID, err))
		}
	}
	h.logf("fallback roots restored after Silo: %d library paths added back", len(report.Added))
	return errors.Join(append(failed, syncErr)...)
}
