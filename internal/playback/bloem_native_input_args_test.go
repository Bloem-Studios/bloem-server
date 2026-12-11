package playback

import (
	"context"
	"slices"
	"testing"
)

func TestBloemNativeInputSourceStripsLocalFileRestrictions(t *testing.T) {
	source := &TranscodeInputSource{
		Open: func(context.Context, TranscodeOpts) (TranscodeInput, error) {
			return nil, nil
		},
	}

	assertNoFileWhitelist := func(t *testing.T, name string, args []string) {
		t.Helper()
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-protocol_whitelist" && args[i+1] == "file" {
				t.Fatalf("%s unexpectedly carries -protocol_whitelist file: %v", name, args)
			}
		}
		if !slices.Contains(args, "http,tcp") {
			t.Fatalf("%s missing http,tcp protocol whitelist: %v", name, args)
		}
	}

	t.Run("buildFFmpegArgs", func(t *testing.T) {
		args := buildFFmpegArgs(TranscodeOpts{
			InputPath:   "http://127.0.0.1:41234/source",
			InputFormat: "mov",
			InputSource: source,
			OutputDir:   t.TempDir(),
		})
		assertNoFileWhitelist(t, "buildFFmpegArgs", args)
	})

	t.Run("buildPrepareFileArgs", func(t *testing.T) {
		args := restrictSourceInputArgs(buildPrepareFileArgs(TranscodeOpts{
			InputPath:   "http://127.0.0.1:41234/source",
			InputFormat: "mov",
			InputSource: source,
		}, "/tmp/out.mp4"), "mov")
		assertNoFileWhitelist(t, "buildPrepareFileArgs", args)
	})

	t.Run("buildRemuxArgsWithLeadingPictureDropV3", func(t *testing.T) {
		args := restrictSourceInputArgs(buildRemuxArgsWithLeadingPictureDropV3(
			"http://127.0.0.1:41234/source", "mp4", 0, false, 0, 0, false, false, 0, 0, 0, false, "", nil,
		), "matroska")
		assertNoFileWhitelist(t, "buildRemuxArgsWithLeadingPictureDropV3", args)
	})
}
