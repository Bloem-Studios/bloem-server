package libraryingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/scanner"
	"github.com/Silo-Server/silo-server/internal/storageplugin"
	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// ConfigureNativeMovies is startup-only, before this coordinator or its reader
// and resource store admit work. False is the default. The host must complete
// playback acceptance before setting ready in production; configuring budgets
// alone does not release the hold. No setting or API request may call this.
// Every numerical limit is explicit. File-specific lifetime callbacks are
// supplied from OpenScanEntry, never retained from this configuration.
func (c *StorageScanner) ConfigureNativeMovies(ready bool, reader *nativestorage.ScanReader, cfg scanner.NativeProbeConfig) error {
	if c == nil || c.resources == nil {
		return storagesource.ErrSourceUnavailable
	}
	if ready && (reader == nil || cfg.Input.MaxBytes <= 0 || cfg.Input.ChunkBytes <= 0 || cfg.Input.ChunkBytes > 8<<20 ||
		cfg.Input.MaxConcurrentReads <= 0 || cfg.Input.MaxConcurrentReads > 8 || cfg.Input.Timeout <= 0 || cfg.MaxJSONBytes <= 0 || cfg.MaxStderrBytes <= 0) {
		return scanner.ErrNativeProbeInvalid
	}
	cfg.Input.CancelSource, cfg.Input.Reauthorize, cfg.Input.ReleaseHost = nil, nil, nil
	c.nativeMovieReady, c.movieReader, c.movieProbeConfig = ready, reader, cfg
	c.resources.SetNativeMovieReady(ready)
	if reader != nil {
		reader.SetNativeMovieReady(ready)
	}
	return nil
}

// preparedMovies is one movie page ready to publish: its movie files (probed,
// or unchanged and not read) and the subtitle sidecars it lists.
type preparedMovies struct {
	movies   []scanner.StorageMovie
	sidecars []scanner.StorageSeriesSidecar
	skipped  int
	excluded []string
	// unreadable counts files left out because their own bytes failed the
	// probe (classifyStorageMovieProbe); the scan reports them as errors.
	unreadable int
}

// prepareMovies probes the page's movie files and keeps its subtitle
// sidecars for their movie. Files Silo's walk would not publish (extras,
// samples, ignored folders) are neither opened nor probed; their IDs are
// returned so a file published by an older scan goes missing.
func (c *StorageScanner) prepareMovies(ctx context.Context, folder *models.MediaFolder, location storagesource.Location, source storagesource.SourceConfig, lease storagesource.Lease, checkpoint storagesource.Checkpoint, page *storagev1.ListResponse) (preparedMovies, error) {
	var out preparedMovies
	if !c.nativeMovieReady || c.movieReader == nil {
		return out, storagesource.ErrSourceUnavailable
	}
	// Retain only our own validated listing data. The reader seals another copy
	// and proves pinned Stat metadata against exactly that pending checkpoint.
	page = proto.CloneOf(page)
	var candidates, strms []int
	for i, entry := range page.GetEntries() {
		if entry.GetKind() != storagev1.EntryKind_ENTRY_KIND_FILE {
			continue
		}
		if sub, ok := scanner.StorageSeriesSidecarFromEntry(entry); ok {
			out.sidecars = append(out.sidecars, sub)
			continue
		}
		_, video := scanner.NativeMovieDemuxer(entry.GetName())
		strm := c.takesStrm(entry)
		if !video && !strm {
			out.skipped++
			continue
		}
		if scanner.StorageMovieFileSkipped(entry) {
			out.skipped++
			out.excluded = append(out.excluded, entry.GetId())
			continue
		}
		if strm {
			strms = append(strms, i)
		} else {
			candidates = append(candidates, i)
		}
	}
	movies, unreadable, err := c.prepareVideos(ctx, folder, location, source, lease, checkpoint, page, candidates, nil)
	if err != nil {
		return out, err
	}
	out.unreadable = unreadable
	remote, refused, err := c.prepareStrms(ctx, location, source, lease, checkpoint, page, strms, nil)
	if err != nil {
		return out, err
	}
	out.movies = append(movies, remote...)
	out.skipped += len(refused)
	out.excluded = append(out.excluded, refused...)
	return out, nil
}

// prepareVideos probes the page's candidate video files. A file whose
// published row is current for the same listed entry is not opened again: it
// is returned unprobed, and publication keeps its rows. A file the probe gate
// refuses is left out: it stays listed but unpublished. So is a file whose own
// bytes fail the probe (classifyStorageMovieProbe), counted in unreadable and
// logged, so one bad file no longer fails its whole location: an MP4 behind a
// .mkv name, or a zero-filled fallback copy, did on 2026-12-08. A failure of the
// storage, the run or the scan still fails the page. page must be the caller's
// own clone.
func (c *StorageScanner) prepareVideos(ctx context.Context, folder *models.MediaFolder, location storagesource.Location, source storagesource.SourceConfig, lease storagesource.Lease, checkpoint storagesource.Checkpoint, page *storagev1.ListResponse, candidates []int, probes *seriesProbeGate) (videos []scanner.StorageMovie, unreadable int, err error) {
	if len(candidates) == 0 {
		return nil, 0, nil
	}
	entries := make([]*storagev1.Entry, len(candidates))
	for j, i := range candidates {
		entries[j] = page.GetEntries()[i]
	}
	unchanged, err := c.scanner.StorageVideosUnchanged(ctx, folder, location, source.ConfigurationRevision, entries)
	if err != nil {
		return nil, 0, err
	}
	videos = make([]scanner.StorageMovie, 0, len(candidates))
	var probe []int
	for _, i := range candidates {
		entry := page.GetEntries()[i]
		if unchanged[entry.GetId()] {
			videos = append(videos, scanner.UnprobedStorageVideo(entry))
			continue
		}
		if location.FallbackScoped {
			mirrored, ok, err := c.scanner.MirrorStorageVideo(ctx, folder, location, entry)
			if err != nil {
				return nil, 0, err
			}
			if ok {
				videos = append(videos, mirrored)
				continue
			}
		}
		if probes.admit() {
			probe = append(probe, i)
		}
	}
	if len(probe) == 0 {
		return videos, 0, nil
	}
	sealed, err := c.movieReader.AdmitScanPage(ctx, location, source, lease, checkpoint, page)
	if err != nil {
		return nil, 0, err
	}
	for _, i := range probe {
		entry := page.GetEntries()[i]
		if err := probes.wait(ctx); err != nil {
			return nil, 0, err
		}
		file, err := c.movieReader.OpenScanEntry(ctx, sealed, i)
		if err != nil {
			// Gone since the listing (NotFound), or lost (DataLoss): the file's
			// own fault, as for a probe (classifyStorageMovieProbe).
			if reason, fault := classifyStorageMovieProbe(err); fault && ctx.Err() == nil {
				slog.WarnContext(ctx, "storage scan: video cannot be opened; left out", "component", "libraryingest",
					"library_id", folder.ID, "location_id", location.ID, "entry", entry.GetName(), "reason", reason)
				unreadable++
				continue
			}
			return nil, 0, fmt.Errorf("open storage video %q: %w", entry.GetName(), err)
		}
		cfg := c.movieProbeConfig
		cfg.Input.CancelSource, cfg.Input.Reauthorize, cfg.Input.ReleaseHost = file.Cancel, file.Reauthorize, nil
		video, probeErr := c.scanner.ProbeStorageMovie(file.Context(), entry, file, cfg)
		// ScanEntryFile.Close is idempotent: successful ToolInput owns cleanup;
		// failed admission/configuration still leaves this handle with us.
		if err := errors.Join(probeErr, file.Close()); err != nil {
			if reason, fault := classifyStorageMovieProbe(err); fault && ctx.Err() == nil {
				slog.WarnContext(ctx, "storage scan: video unreadable; left out", "component", "libraryingest",
					"library_id", folder.ID, "location_id", location.ID, "entry", entry.GetName(), "reason", reason)
				unreadable++
				continue
			}
			return nil, 0, storageMovieProbeError(entry.GetName(), err)
		}
		videos = append(videos, video)
	}
	return videos, unreadable, nil
}

// storageMovieProbeError names the entry and adds a reason an operator can act
// on. Probe errors omit provider details, tool output and the bridge argument
// by design, so the reason is chosen from typed causes only, never from their
// text. The entry name is already persisted as the file's title hint.
func storageMovieProbeError(name string, err error) error {
	if reason := storageMovieProbeReason(err); reason != "" {
		return fmt.Errorf("probe storage movie %q: %w (%s)", name, err, reason)
	}
	return fmt.Errorf("probe storage movie %q: %w", name, err)
}

func storageMovieProbeReason(err error) string {
	reason, _ := classifyStorageMovieProbe(err)
	return reason
}

// classifyStorageMovieProbe gives storageMovieProbeError's reason and whether
// the failure is the file's own: its bytes are not a movie under its name
// (ffprobe exits, the probe finds no readable video, its output is too large),
// it reads short, or the provider reports it lost (DataLoss) or gone
// (NotFound). Timeouts, read budgets, a changed file, a lost lease, an
// unavailable source (infinidysk also answers a sick file Unavailable, which
// cannot be told from an outage) and a canceled read are not: they fail the
// page, which the scan retries.
func classifyStorageMovieProbe(err error) (reason string, fileFault bool) {
	var exit *exec.ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out reading the file", false
	case errors.Is(err, nativestorage.ErrToolInputBudget):
		return "read budget exhausted", false
	case errors.Is(err, nativestorage.ErrToolInputBusy):
		return "too many concurrent reads", false
	case errors.Is(err, scanner.ErrNativeProbeOutputBudget):
		return "probe output too large", true
	case errors.Is(err, storagesource.ErrReferenceConflict):
		return "the file changed during the scan", false
	case errors.Is(err, storagesource.ErrStaleLease):
		return "the scan lost its lease", false
	case errors.Is(err, storageplugin.ErrUnavailable), errors.Is(err, storagesource.ErrSourceUnavailable):
		return "storage source unavailable", false
	}
	// A canceled read also kills ffprobe: never the file's fault.
	canceled := errors.Is(err, context.Canceled)
	if code := status.Code(err); code != codes.OK && code != codes.Unknown {
		return "provider read failed: " + code.String(), !canceled && (code == codes.DataLoss || code == codes.NotFound)
	}
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "provider returned a short read", !canceled
	case errors.As(err, &exit):
		return "ffprobe could not read the file", !canceled
	case errors.Is(err, scanner.ErrNativeProbeInvalid):
		return "not a readable movie", !canceled
	case canceled:
		return "the read was interrupted", false
	}
	return "", false
}

// publishMoviePage publishes a movie page and records the sidecars that now
// have their movie, pairing them with the directory's movies as a TV page
// pairs them with its episodes. It returns the directory state to keep once
// the page commits.
func (c *StorageScanner) publishMoviePage(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location, configurationRevision int64, movies []scanner.StorageMovie, dir *seriesDirectory, directoryID string, sidecars []scanner.StorageSeriesSidecar) (scanner.StorageMoviePublishResult, seriesDirectory, error) {
	videos := make([]*storagev1.Entry, len(movies))
	for i, movie := range movies {
		videos[i] = movie.Entry
	}
	paired, next := dir.pair(directoryID, videos, sidecars)
	var result scanner.StorageMoviePublishResult
	if len(movies) > 0 {
		var err error
		if result, err = c.scanner.PublishStorageMoviesTx(ctx, tx, folder, location, configurationRevision, movies); err != nil {
			return result, next, err
		}
	}
	return result, next, c.scanner.AttachStorageSidecarsTx(ctx, tx, folder, location, paired)
}
