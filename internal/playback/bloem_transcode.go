package playback

import "strconv"

// Encoder latency presets for TranscodeOpts.EncoderPreset (Live TV).
const (
	EncoderPresetLowLatency = "low_latency"
	EncoderPresetBalanced   = "balanced"
	EncoderPresetQuality    = "quality"
)

// encoderPresetOverride maps an explicit EncoderPreset to the CPU encoder
// preset videoPreset returns. ok is false when upstream's choice applies.
func encoderPresetOverride(opts TranscodeOpts) (string, bool) {
	switch opts.EncoderPreset {
	case EncoderPresetLowLatency:
		return "ultrafast", true
	case EncoderPresetBalanced:
		return "veryfast", true
	}
	return "", false
}

func nvencPresetArgs(preset string) []string {
	switch preset {
	case EncoderPresetLowLatency:
		return []string{"-preset", "p2", "-tune", "ll"}
	case EncoderPresetBalanced:
		return []string{"-preset", "p4"}
	default:
		return nil
	}
}

// bloemApplyNVENCArgs applies Bloem's explicit Live TV EncoderPreset on top of
// Silo's default NVENC flags. When EncoderPreset is empty (VOD), Silo's args
// stay untouched.
func bloemApplyNVENCArgs(args []string, opts TranscodeOpts) []string {
	if opts.EncoderPreset == "" {
		return args
	}
	if n := len(args); n >= 4 && args[n-4] == "-preset" && args[n-3] == "p2" && args[n-2] == "-rc-lookahead" && args[n-1] == "0" {
		args = args[:n-4]
	}
	return append(args, nvencPresetArgs(opts.EncoderPreset)...)
}

// bloemAdjustAACArgs applies Bloem's source-aware EffectiveAudioChannels
// ceiling (downmixing fragile lossless surround and avoiding upmixing) to the
// AAC arguments Silo just appended, keeping Silo's other flags intact.
func bloemAdjustAACArgs(args []string, opts TranscodeOpts, channels int) ([]string, int) {
	effective := EffectiveAudioChannels(opts.SourceAudioChannels, opts.TargetAudioChannels, opts.SourceAudioCodec)
	if effective == channels {
		return args, channels
	}
	_, bitrateKbps := ResolveAACOutputV3(effective, opts.TargetAudioBitrateKbps)
	if n := len(args); n >= 8 && args[n-8] == "-c:a" && args[n-7] == "aac" && args[n-6] == "-b:a" && args[n-4] == "-ac" {
		args[n-5] = strconv.Itoa(bitrateKbps) + "k"
		args[n-3] = strconv.Itoa(effective)
	}
	return args, effective
}

func x264LatencyArgs(preset string) []string {
	if preset == EncoderPresetLowLatency {
		return []string{"-tune", "zerolatency"}
	}
	return nil
}
