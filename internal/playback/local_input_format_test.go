package playback

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nodesource"
)

// A local library file is held to the cataloged demuxers, as a relayed input
// is: its bytes must not pick a manifest demuxer that opens other files.
func TestBuildFFmpegArgsHoldsLocalInputToCatalogedDemuxers(t *testing.T) {
	args := buildFFmpegArgs(TranscodeOpts{
		InputPath:        "/media/movie.mkv",
		OutputDir:        t.TempDir(),
		TargetCodecVideo: "copy",
		TargetCodecAudio: "copy",
	})
	input := slices.Index(args, "-i")
	if input < 0 || args[input+1] != "/media/movie.mkv" {
		t.Fatalf("no -i /media/movie.mkv in %q", args)
	}
	whitelist := slices.Index(args, "-format_whitelist")
	if whitelist < 0 || whitelist > input || args[whitelist+1] != nodesource.AdmittedFormats {
		t.Fatalf("local input has no -format_whitelist %s before -i: %q", nodesource.AdmittedFormats, args)
	}
}

// A sidecar is read with the demuxer its format names. An .ass sidecar holding
// a DASH manifest must not make FFmpeg read the media file the manifest names.
func TestLoadExternalSubtitleAsVTTUsesTheSidecarFormatsDemuxer(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()

	ass := filepath.Join(dir, "Movie.en.ass")
	writeTestFile(t, ass, `[Script Info]
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`+assEventLine+": 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Real sidecar line\n")
	vtt, err := LoadExternalSubtitleAsVTT(context.Background(), models.ExternalSubtitle{Path: ass, Format: "ass"}, ffmpeg)
	if err != nil || !strings.Contains(string(vtt), "Real sidecar line") {
		t.Fatalf("ASS sidecar: %q, %v", vtt, err)
	}

	srt := filepath.Join(dir, "elsewhere", "private.srt")
	writeTestFile(t, srt, "1\n00:00:00,000 --> 00:00:01,000\nPrivate line\n")
	target := filepath.Join(dir, "elsewhere", "private.mp4")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-i", srt, "-c:s", "mov_text", target).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not write a fixture: %v: %s", err, out)
	}
	disguised := filepath.Join(dir, "Other.en.ass")
	writeTestFile(t, disguised, `<?xml version="1.0"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static" mediaPresentationDuration="PT1S" profiles="urn:mpeg:dash:profile:isoff-on-demand:2011">
 <Period><AdaptationSet mimeType="application/mp4" contentType="text"><Representation id="1" bandwidth="1000">
  <BaseURL>file://`+target+`</BaseURL>
 </Representation></AdaptationSet></Period>
</MPD>
`)
	vtt, err = LoadExternalSubtitleAsVTT(context.Background(), models.ExternalSubtitle{Path: disguised, Format: "ass"}, ffmpeg)
	if strings.Contains(string(vtt), "Private line") {
		t.Fatalf("an .ass sidecar read another file through a content-chosen demuxer: %q", vtt)
	}
	_ = err // the ASS demuxer finds no events in the manifest; failing or empty are both safe

	sub := filepath.Join(dir, "Movie.en.sub")
	writeTestFile(t, sub, "{10}{50}MicroDVD line\n")
	vtt, err = LoadExternalSubtitleAsVTT(context.Background(), models.ExternalSubtitle{Path: sub, Format: "sub"}, ffmpeg)
	if err != nil || !strings.Contains(string(vtt), "MicroDVD line") {
		t.Fatalf("MicroDVD sidecar: %q, %v", vtt, err)
	}
}

// assEventLine is ASS's event keyword, spelled out of the spell checker's
// reach.
const assEventLine = "Dial" + "ogue"

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
