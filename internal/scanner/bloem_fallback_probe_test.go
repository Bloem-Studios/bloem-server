package scanner

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// A fake ffprobe whose header has no duration and whose packet scan finds
// ten seconds of video.
const noDurationFFprobe = `#!/bin/sh
case " $* " in
  *" -show_format "*)
    printf '%s\n' '{"format":{"format_name":"matroska,webm","size":"1258000000"},"streams":[{"codec_type":"video","codec_name":"h264","avg_frame_rate":"1/1"}]}'
    ;;
  *" packet=pts_time "*)
    printf '0\n1\n2\n3\n4\n5\n6\n7\n8\n9\n'
    ;;
  *)
    exit 1
    ;;
esac
`

// The scan's probe of a file under a fallback root reads its header but
// never scans every packet for a duration the header leaves out: that scan
// reads the whole file, from storage where every read costs. Playback's
// repair probe of a copy being played still measures it.
func TestScanProbeOfAFallbackCopySkipsThePacketScan(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	ffprobePath := filepath.Join(t.TempDir(), "ffprobe")
	writeFakeTool(t, ffprobePath, noDurationFFprobe)
	ctx := context.Background()

	probe, err := ProbeFile(ctx, ffprobePath, "/media/tv/e1.mkv")
	if err != nil || probe.Duration == 0 {
		t.Fatalf("a primary file's scan probe: duration %v, %v; want the packet scan's", probe, err)
	}
	probe, err = ProbeFile(ctx, ffprobePath, "/fb/tv/e1.mkv")
	if err != nil || probe.Duration != 0 || probe.CodecVideo != "h264" {
		t.Fatalf("a copy's scan probe: %+v, %v; want its header with no duration", probe, err)
	}
	probe, err = probeFileStreamsOnly(ctx, ffprobePath, "/fb/tv/e1.mkv")
	if err != nil || probe.Duration == 0 {
		t.Fatalf("playback's repair probe of a copy: %+v, %v; want the packet scan's duration", probe, err)
	}
}

// A copy the scan probed, whose only gap is the duration its header lacks,
// is not probed again by later scans: the scan would only skip the packet
// scan again. Any other gap, and a primary's missing duration, still are.
func TestScanRepairLeavesACopyWithOnlyAnUnknownDuration(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	probed := time.Now()
	row := func(path string) *scanStateFile {
		return &scanStateFile{
			FilePath: path, FileSize: 1 << 30, Duration: 2700, ProbeSource: probeSourceLocal, ProbeUpdatedAt: &probed,
			Container: "matroska", CodecVideo: "h264", Resolution: "1080p", HasVideoTracks: true,
			HasNonImageVideoTracks: true, CodecAudio: "aac", HasAudioTracks: true, HasChapters: true,
		}
	}
	copyRow, primary := row("/fb/tv/e1.mkv"), row("/media/tv/e1.mkv")
	if needsCriticalProbeRepairScanState(copyRow) {
		t.Fatal("the fixture with a duration needs repair; it must be complete but for the duration")
	}
	copyRow.Duration, primary.Duration = 0, 0
	mtime := time.Now()

	fallbackroots.SetDefault(nil)
	if !scanStateNeedsProbeRepair(copyRow, copyRow.FileSize, mtime, true) {
		t.Fatal("with no registry, a row with no duration is not repaired")
	}
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	if scanStateNeedsProbeRepair(copyRow, copyRow.FileSize, mtime, true) {
		t.Fatal("a copy with only an unknown duration is probed again")
	}
	if !scanStateNeedsProbeRepair(primary, primary.FileSize, mtime, true) {
		t.Fatal("a primary with no duration is not repaired")
	}
	copyRow.Container = ""
	if !scanStateNeedsProbeRepair(copyRow, copyRow.FileSize, mtime, true) {
		t.Fatal("a copy with another gap is not repaired")
	}
}
