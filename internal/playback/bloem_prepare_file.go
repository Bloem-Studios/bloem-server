package playback

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/procgroup"
	"github.com/Silo-Server/silo-server/internal/tonemap"
)

// errPrepareSourceUnbound refuses a native input that arrived without a
// source: its catalog path is a reference, never a file ffmpeg may open.
var errPrepareSourceUnbound = errors.New("prepare-file: source input is not available")

// prepareContextFile is PrepareFile's hook for inputs that are not files on
// this host. A source installed on opts, bound to the request (a worker's
// native grant) or offered by the request's context-scoped media host (the
// API's download preparation) is prepared through the supervised input
// bridge. A native location without one is refused rather than handed to
// ffmpeg. Every other input reports false, and PrepareFile reads its path.
func prepareContextFile(ctx context.Context, opts TranscodeOpts, outputPath string) (bool, error) {
	if opts.InputSource != nil {
		return true, prepareSourceFile(ctx, opts, outputPath)
	}
	if !TranscodeInputSourceMatches(ctx, opts.InputPath) && contextMediaHost(ctx, opts.InputPath) == nil {
		if procgroup.NativeLocation(opts.InputPath) {
			return true, errPrepareSourceUnbound
		}
		return false, nil
	}
	opts, err := bindTranscodeInput(ctx, opts)
	if err != nil {
		return true, fmt.Errorf("prepare-file: %w", err)
	}
	if opts.InputSource == nil {
		return true, errPrepareSourceUnbound
	}
	return true, prepareSourceFile(ctx, opts, outputPath)
}

// prepareSourceFile is PrepareFile for a typed source. It follows PrepareFile
// step by step: the same encoder, hardware and tone-map resolution, the same
// arguments (with the source's fixed demuxer), the same retries (software
// encoding for VideoToolbox, and CPU decoding, then software, after a GPU
// decoder rejection) and the same atomic finalization. Each run opens the
// source afresh, so a retry rechecks the source's authority. ffmpeg's
// diagnostics never reach the prepare log or an error, as for every native
// execution, because they would name the private input address; a private
// tail only classifies the failure.
func prepareSourceFile(ctx context.Context, opts TranscodeOpts, outputPath string) error {
	if outputPath == "" {
		return errors.New("prepare-file: empty output path")
	}
	opts = normalizeTranscodeOptsContext(ctx, opts)
	if err := validateTranscodeInput(opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	if err := validateToneMapOpts(opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil { //nolint:gosec // as PrepareFile: the node serves this directory
		return fmt.Errorf("prepare-file: create output dir: %w", err)
	}
	partPath := outputPath + ".part"
	_ = os.Remove(partPath)

	hwDevice, releaseHWDevice := AcquireHWDevice(opts.HWDevice, opts.HWAccel)
	opts.HWDevice = hwDevice
	defer releaseHWDevice()
	var err error
	if opts, err = resolveHEVCTranscodeEncoder(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	if opts, err = resolveVAAPIRateControl(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	if opts.HWAccel == transcodeHWNone {
		releaseHWDevice()
	}
	if opts, err = resolveNVENCOverlayCUDAContext(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	if opts, err = resolveGPUTextSubtitleContext(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	opts = resolveBitmapSubtitleFit(opts)
	if opts, err = resolveHardwareDeinterlace(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	// As PrepareFile: probe the SDR encoder capabilities for the prepared encode.
	capOpts := opts
	capOpts.preparedFileEncode = !strings.EqualFold(opts.TargetCodecVideo, codecCopyV3)
	if capOpts, err = resolveSDRCapabilitiesContext(ctx, capOpts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}
	opts.sdrCaps = capOpts.sdrCaps
	// A typed source validates its tone-map revision through its own Validate.
	if err := validateToneMapSource(ctx, opts); err != nil {
		return fmt.Errorf("prepare-file: %w", err)
	}

	logs := newPrepareLogWriter(ctx, opts)
	// As PrepareFile: whether the last failed attempt wrote any of the
	// artifact, which only an attempt past encoder startup does.
	wroteOutput := false
	runOnce := func(runOpts TranscodeOpts) error {
		var runErr error
		wroteOutput, runErr = runSourcePrepare(ctx, runOpts, partPath, logs)
		return runErr
	}
	// As PrepareFile: a software retry, or the CPU-decode (or CPU subtitle
	// composite) pipeline. A frozen hardware tone-map recipe takes only the
	// failed overlay_cuda composite retry. err's message carries no FFmpeg
	// diagnostics.
	retry := func(err error) error {
		if retryAccel := StartupRetryHWAccel(opts); retryAccel != opts.HWAccel {
			slog.WarnContext(ctx, "prepared encode failed; retrying with software encoding",
				"hw_accel", opts.HWAccel, "output", outputPath, "error", err)
			logs.event("retrying with software encoding", "")
			retryOpts := opts
			retryOpts.HWAccel = retryAccel
			return runOnce(retryOpts)
		}
		decodeRetry := NewSoftwareDecodeRetryPipeline(opts, err)
		if !decodeRetry.Enabled() {
			return err
		}
		slog.WarnContext(ctx, "prepared encode failed in the hardware decoder; retrying with CPU decoding",
			"hw_accel", opts.HWAccel, "output", outputPath, "error", err)
		logs.event("retrying with CPU decoding", "")
		for {
			err = runOnce(decodeRetry.Current())
			if err == nil || ctx.Err() != nil || wroteOutput || !decodeRetry.AdvanceAfterFailure("") {
				return err
			}
			if decodeRetry.Current().HWAccel == transcodeHWNone {
				releaseHWDevice()
			}
			logs.event("retrying with software encoding", "")
		}
	}
	err = runOnce(opts)
	if err != nil && ctx.Err() == nil && (opts.ToneMapMode != tonemap.ModeHardware || errors.Is(err, ErrGPUCompositeFailed)) {
		err = retry(err)
	}
	if err != nil {
		return err
	}
	if err := syncPreparedFile(partPath); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("prepare-file: sync artifact: %w", err)
	}
	if err := os.Rename(partPath, outputPath); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("prepare-file: finalize artifact: %w", err)
	}
	if err := syncPreparedDirectory(filepath.Dir(outputPath)); err != nil {
		return fmt.Errorf("prepare-file: sync artifact directory: %w", err)
	}
	return nil
}

// runSourcePrepare runs one ffmpeg encode from a freshly opened source. It
// returns only after the child and every source read have joined. On failure
// it reports whether the attempt had written any of the artifact, and marks
// the error from the run's private stderr tail without adding its text.
func runSourcePrepare(ctx context.Context, opts TranscodeOpts, partPath string, logs *prepareLogWriter) (wroteOutput bool, err error) {
	runCtx, executionOpts, input, err := prepareTranscodeInput(ctx, opts)
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrTranscodeFailed, err)
	}
	args := restrictSourceInputArgs(buildPrepareFileArgs(executionOpts, partPath), opts.InputFormat)
	bin := opts.FFmpegPath
	if bin == "" {
		bin = ffmpegBinary()
	}
	cmd := fspath.CommandContext(runCtx, bin, args...)
	configureTranscodeInputCommand(cmd, input)
	cmd.Stderr = input.classificationStderr()
	if opts.PrepareProgressSink != nil {
		// As PrepareFile's own run: copied video keeps the source's own
		// timing, so a remux reads out_time alone.
		frameRate := opts.SourceFrameRate
		if opts.AudioOnly || opts.TargetCodecVideo == codecCopyV3 {
			frameRate = 0
		}
		cmd.Stdout = newPrepareProgressWriter(opts.PrepareProgressSink, opts.TotalDuration, frameRate)
	}
	cmd.WaitDelay = 3 * time.Second
	if logs != nil {
		logs.setHWAccel(opts.HWAccel)
	}
	logs.event("ffmpeg process starting", "")
	if err := cmd.Start(); err != nil {
		_ = os.Remove(partPath)
		return false, fmt.Errorf("%w: %w", ErrTranscodeFailed, input.complete(err))
	}
	err = input.complete(waitTranscodeInputProcess(runCtx, cmd))
	logs.flush()
	if err != nil {
		info, statErr := os.Stat(partPath)
		wroteOutput = statErr == nil && info.Size() > 0
		_ = os.Remove(partPath)
		logs.event("ffmpeg process exit error", formatWaitError(err))
		return wroteOutput, input.classifyGeneration(fmt.Errorf("%w: %w", ErrTranscodeFailed, err), opts)
	}
	logs.event("ffmpeg process exited", "")
	return false, nil
}
