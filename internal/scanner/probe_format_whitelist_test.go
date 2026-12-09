package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A library file's bytes must not choose a demuxer outside the containers the
// scanner catalogs. A DASH manifest named .mkv would otherwise be read by the
// dash demuxer, which opens the media file its BaseURL names anywhere on the
// filesystem, and the scanner would catalog that file's streams as this one's.
func TestProbeRefusesManifestDisguisedAsMedia(t *testing.T) {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if out, err := exec.Command(ffprobe, "-hide_banner", "-demuxers").Output(); err != nil || !strings.Contains(string(out), " dash ") {
		t.Skip("ffprobe has no dash demuxer")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere", "private.mp4")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=123x45:rate=1:duration=1", "-c:v", "mpeg4", target).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not write a fixture: %v: %s", err, out)
	}
	manifest := `<?xml version="1.0"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static" mediaPresentationDuration="PT1S" profiles="urn:mpeg:dash:profile:isoff-on-demand:2011">
 <Period><AdaptationSet mimeType="video/mp4"><Representation id="1" bandwidth="1000" width="123" height="45">
  <BaseURL>file://` + target + `</BaseURL>
 </Representation></AdaptationSet></Period>
</MPD>
`
	disguised := filepath.Join(dir, "library", "Movie (2024).mkv")
	if err := os.MkdirAll(filepath.Dir(disguised), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disguised, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	probe, err := ProbeFile(context.Background(), ffprobe, disguised)
	if err == nil {
		t.Fatalf("ProbeFile accepted a DASH manifest named .mkv: video %q, %d video tracks", probe.CodecVideo, len(probe.VideoTracks))
	}
	if !IsProbeRejection(context.Background(), disguised, err) {
		t.Fatalf("refusal is not a probe rejection, so the scan would retry it: %v", err)
	}
}

func TestAdmittedFormat(t *testing.T) {
	for name, want := range map[string]bool{
		"matroska,webm":           true,
		"mov,mp4,m4a,3gp,3g2,mj2": true,
		"mpegts":                  true,
		"mp3":                     true,
		"dash":                    false,
		"concat":                  false,
		"hls":                     false,
		"imf":                     false,
		"image2":                  false,
	} {
		if got := admittedFormat(name); got != want {
			t.Errorf("admittedFormat(%q) = %v, want %v", name, got, want)
		}
	}
}
