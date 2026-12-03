package scanner

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// The probe of a file under a fallback root reads its header but never
// scans every packet for a duration the header leaves out: that scan reads
// the whole file, from storage where every read costs. The duration stays
// unknown, as when the scan fails.
func TestProbeOfAFallbackCopySkipsThePacketScan(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb"}}))
	ffprobePath := filepath.Join(t.TempDir(), "ffprobe")
	writeFakeTool(t, ffprobePath, `#!/bin/sh
case " $* " in
  *" -show_format "*)
    printf '%s\n' '{"format":{"size":"1258000000"},"streams":[{"codec_type":"video","codec_name":"h264","avg_frame_rate":"1/1"}]}'
    ;;
  *" packet=pts_time "*)
    printf '0\n1\n2\n3\n4\n5\n6\n7\n8\n9\n'
    ;;
  *)
    exit 1
    ;;
esac
`)
	probe, err := ProbeFile(context.Background(), ffprobePath, "/media/tv/e1.mkv")
	if err != nil || probe.Duration == 0 {
		t.Fatalf("a primary file's probe: duration %v, %v; want the packet scan's", probe, err)
	}
	probe, err = ProbeFile(context.Background(), ffprobePath, "/fb/tv/e1.mkv")
	if err != nil || probe.Duration != 0 || probe.CodecVideo != "h264" {
		t.Fatalf("a copy's probe: %+v, %v; want its header with no duration", probe, err)
	}
}
