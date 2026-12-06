package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	evt "github.com/Silo-Server/silo-server/internal/events"
	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// playbackPreflightStatTimeout bounds the preflight stat, so a hung storage
// mount answers a retryable 503 instead of holding the request open.
const playbackPreflightStatTimeout = 3 * time.Second

// playbackSourceRetryAfterSeconds is the Retry-After of a source_unavailable answer.
const playbackSourceRetryAfterSeconds = 5

// PlaybackCodeSourceUnavailable is the code of the retryable 503 a playback
// request answers while its source's storage is in trouble; v2 maps it to
// its own problem type (apiv2.TypePlaybackSourceUnavailable).
const PlaybackCodeSourceUnavailable = "source_unavailable"

const (
	playbackSourceUnavailableCode    = PlaybackCodeSourceUnavailable
	playbackSourceUnavailableMessage = "Source media is temporarily unavailable"
)

// playbackPreflightStat is the preflight's stat, a seam for tests.
var playbackPreflightStat = fspath.StatContext

// playbackStorageProbe checks a library root after a file under it was not
// found, a seam for tests.
var playbackStorageProbe = func(ctx context.Context, root string) rootcheck.Result {
	return rootcheck.ProbeWithTimeout(ctx, root, rootcheck.DefaultProbeTimeout)
}

// errPlaybackSourceUnavailable is what an unavailable preflight error wraps.
// It is deliberately not a not-exist error: the stream handler ends a session
// whose file is gone (handleTransportStartFailure), and a storage outage must
// leave the session retryable.
var errPlaybackSourceUnavailable = errors.New("source media storage is unavailable")

// newPlaybackSourceUnavailableError is the preflight's answer while the
// file's storage is in trouble: the file may be fine, so it is a retryable
// 503 and the file is not marked missing.
func newPlaybackSourceUnavailableError() error {
	return &playbackFilePreflightError{unavailable: true, err: errPlaybackSourceUnavailable}
}

// isPlaybackFileUnavailable reports whether a preflight failed because the
// file's storage is in trouble rather than because the file is gone.
func isPlaybackFileUnavailable(err error) bool {
	var target *playbackFilePreflightError
	if errors.As(err, &target) && target.unavailable {
		return true
	}
	return errors.Is(err, errPlaybackSourceUnavailable)
}

// writePlaybackSourceUnavailable writes the retryable v1 503 for an
// unavailable source and reports whether err was one.
func writePlaybackSourceUnavailable(w http.ResponseWriter, err error) bool {
	if !isPlaybackFileUnavailable(err) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(playbackSourceRetryAfterSeconds))
	writeError(w, http.StatusServiceUnavailable, playbackSourceUnavailableCode, playbackSourceUnavailableMessage)
	return true
}

// playbackSourceUnavailableOperationError is the v2 answer for an
// unavailable source.
func playbackSourceUnavailableOperationError() *PlaybackOperationError {
	return &PlaybackOperationError{
		Status:     http.StatusServiceUnavailable,
		Code:       playbackSourceUnavailableCode,
		Message:    playbackSourceUnavailableMessage,
		RetryAfter: playbackSourceRetryAfterSeconds,
	}
}

// bloemStoragePreflight stands in for the stat in Silo's preflightPlaybackFile
// once a storage trouble tracker is installed; without one it reports
// handled=false and Silo's stat runs unchanged. It learns storage trouble
// from real failures only and never probes healthy storage on its own:
//
//  1. A file in trouble, or under a troubled folder, is unavailable at once,
//     without touching the storage.
//  2. The stat is bounded by playbackPreflightStatTimeout.
//  3. A stat that times out (the request still alive) or fails with a storage
//     errno marks the file's folder in trouble, resolved off the request
//     path, and answers unavailable.
//  4. Not found keeps Silo's behavior, the file is marked missing, and an
//     asynchronous check of its folder marks the folder in trouble when it is
//     unreachable or empty (a lost mount answers not found for every file).
//  5. A request that ended on the way knows nothing about the file: it
//     returns its own error and marks nothing.
//  6. Any other failure keeps Silo's answer.
func bloemStoragePreflight(
	ctx context.Context,
	file *models.MediaFile,
	marker MissingFileMarker,
	eventsHub *evt.Hub,
) (handled bool, err error) {
	if bloemPreflightSkipped(ctx, file) {
		return true, nil
	}
	if file == nil || storagetrouble.Default() == nil {
		return false, nil
	}
	if storagetrouble.InTrouble(file.ID, file.FilePath) {
		return true, newPlaybackSourceUnavailableError()
	}
	statCtx, cancel := context.WithTimeout(ctx, playbackPreflightStatTimeout)
	_, statErr := playbackPreflightStat(statCtx, file.FilePath)
	cancel()
	if statErr == nil {
		return true, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return true, &playbackFilePreflightError{err: ctxErr}
	}
	if errors.Is(statErr, context.DeadlineExceeded) {
		bloemStorageTrouble.report(ctx, storageTroubleMark, file, "stat_timeout")
		return true, newPlaybackSourceUnavailableError()
	}
	if reason, ok := storageErrnoReason(statErr); ok {
		bloemStorageTrouble.report(ctx, storageTroubleMark, file, reason)
		return true, newPlaybackSourceUnavailableError()
	}
	if os.IsNotExist(statErr) {
		markPlaybackFileMissing(ctx, file, marker, eventsHub)
		bloemStorageTrouble.report(ctx, storageTroubleCheck, file, "")
		return true, &playbackFilePreflightError{notFound: true, err: statErr}
	}
	return true, &playbackFilePreflightError{err: statErr}
}

// storageErrnos are the errors that mean the storage, not the file, failed.
var storageErrnos = []struct {
	errno  syscall.Errno
	reason string
}{
	{syscall.EIO, "eio"},
	{syscall.ENOTCONN, "enotconn"},
	{syscall.ESTALE, "estale"},
	{syscall.ETIMEDOUT, "etimedout"},
	{syscall.EHOSTDOWN, "ehostdown"},
}

func storageErrnoReason(err error) (string, bool) {
	for _, e := range storageErrnos {
		if errors.Is(err, e.errno) {
			return e.reason, true
		}
	}
	return "", false
}

// StorageFolderResolver maps file paths of one library to the library roots
// holding them. It runs off the request path and may query the database.
// The result is aligned with paths; a path under no root gets a zero Folder.
type StorageFolderResolver interface {
	ResolveStorageFolders(ctx context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error)
}

// SetStorageFolderResolver installs the resolver the preflight uses to find
// a failing file's folder. nil removes it, and failures are then not
// attributed to any folder.
func SetStorageFolderResolver(r StorageFolderResolver) {
	bloemStorageTrouble.mu.Lock()
	bloemStorageTrouble.resolver = r
	bloemStorageTrouble.mu.Unlock()
}

type storageTroubleOp int

const (
	// storageTroubleMark marks the resolved folder in trouble.
	storageTroubleMark storageTroubleOp = iota
	// storageTroubleCheck probes the resolved folder and marks it when it
	// is unreachable or empty.
	storageTroubleCheck
)

const (
	// storageTroubleJobTimeout bounds one batch of folder resolution and probes.
	storageTroubleJobTimeout = 30 * time.Second
	// storageTroubleMaxPending caps the paths one library batch collects;
	// files of one library share a handful of roots, so more add nothing.
	storageTroubleMaxPending = 256
)

type storageTroubleKey struct {
	op        storageTroubleOp
	libraryID int
}

// storageTroubleReporter resolves failing files to their folders off the
// request path. Reports for one library and operation coalesce into one
// running job, which drains the paths reported while it works.
type storageTroubleReporter struct {
	mu       sync.Mutex
	resolver StorageFolderResolver
	pending  map[storageTroubleKey]map[string]string // path -> reason
	wg       sync.WaitGroup
}

var bloemStorageTrouble = &storageTroubleReporter{}

func (r *storageTroubleReporter) report(ctx context.Context, op storageTroubleOp, file *models.MediaFile, reason string) {
	if storagetrouble.Default() == nil || file.MediaFolderID <= 0 || file.FilePath == "" {
		return
	}
	key := storageTroubleKey{op: op, libraryID: file.MediaFolderID}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.resolver == nil {
		return
	}
	if r.pending == nil {
		r.pending = make(map[storageTroubleKey]map[string]string)
	}
	paths, running := r.pending[key]
	if !running {
		paths = make(map[string]string)
		r.pending[key] = paths
	}
	if _, seen := paths[file.FilePath]; !seen && len(paths) < storageTroubleMaxPending {
		paths[file.FilePath] = reason
	}
	if running {
		return
	}
	r.wg.Add(1)
	go r.run(context.WithoutCancel(ctx), key)
}

// run drains the key's pending paths until none are left, then retires the job.
func (r *storageTroubleReporter) run(parent context.Context, key storageTroubleKey) {
	defer r.wg.Done()
	for {
		r.mu.Lock()
		paths := r.pending[key]
		if len(paths) == 0 {
			delete(r.pending, key)
			r.mu.Unlock()
			return
		}
		r.pending[key] = make(map[string]string)
		resolver := r.resolver
		r.mu.Unlock()

		ctx, cancel := context.WithTimeout(parent, storageTroubleJobTimeout)
		r.process(ctx, resolver, key, paths)
		cancel()
	}
}

func (r *storageTroubleReporter) process(ctx context.Context, resolver StorageFolderResolver, key storageTroubleKey, pending map[string]string) {
	tracker := storagetrouble.Default()
	if tracker == nil || resolver == nil {
		return
	}
	paths := make([]string, 0, len(pending))
	for p := range pending {
		paths = append(paths, p)
	}
	folders, err := resolver.ResolveStorageFolders(ctx, key.libraryID, paths)
	if err != nil {
		slog.WarnContext(ctx, "could not resolve the storage folder of a failing playback file",
			"component", "storagetrouble", "library_id", key.libraryID, "error", err)
		return
	}
	done := make(map[storagetrouble.Folder]bool)
	for i, f := range folders {
		if i >= len(paths) || done[f] || !markableStorageFolder(f) {
			continue
		}
		done[f] = true
		switch key.op {
		case storageTroubleMark:
			tracker.MarkFolder(f, pending[paths[i]])
		case storageTroubleCheck:
			if tracker.FolderInTroubleAmong(f.Root, func(libID int) bool { return libID == f.LibraryID }) {
				continue
			}
			res := playbackStorageProbe(ctx, f.Root)
			switch {
			case !res.Reachable:
				tracker.MarkFolder(f, res.ErrorCode)
			case res.Empty:
				tracker.MarkFolder(f, "empty_root")
			}
		}
	}
}

// markableStorageFolder refuses a folder the tracker must never hold: an
// empty or relative root, or the filesystem root, would put every path in
// trouble (storagetrouble.Markable).
func markableStorageFolder(f storagetrouble.Folder) bool {
	return f.LibraryID > 0 && storagetrouble.Markable(f.Root) && filepath.Clean(f.Root) == f.Root
}

// wait blocks until every running job has finished; tests use it.
func (r *storageTroubleReporter) wait() { r.wg.Wait() }
