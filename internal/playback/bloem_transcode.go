package playback

import "strconv"

// Encoder latency presets for LiveHLSOpts.EncoderPreset (Live TV).
const (
	EncoderPresetLowLatency = "low_latency"
	EncoderPresetBalanced   = "balanced"
	EncoderPresetQuality    = "quality"
)

// bloemApplyLiveEncoderPreset applies Bloem's Live TV encoder preset to the
// video encoder arguments Silo's appendVideoArgs built, after Silo chose its
// own. Low latency selects the fastest CPU preset with zerolatency tuning, or
// NVENC p2 with low-latency tuning; balanced selects veryfast or p4; quality
// and an empty preset keep Silo's arguments unchanged. Only Live TV calls it.
func bloemApplyLiveEncoderPreset(args []string, preset string) []string {
	encoderAt := lastFlagIndex(args, "-c:v")
	if encoderAt < 0 || encoderAt+1 >= len(args) {
		return args
	}
	switch args[encoderAt+1] {
	case "libx264", "libx265":
		cpuPreset := ""
		switch preset {
		case EncoderPresetLowLatency:
			cpuPreset = "ultrafast"
		case EncoderPresetBalanced:
			cpuPreset = "veryfast"
		}
		if cpuPreset != "" {
			args = setFlagAfter(args, encoderAt, "-preset", cpuPreset)
		}
		if args[encoderAt+1] == "libx264" {
			args = append(args, x264LatencyArgs(preset)...)
		}
	case encoderH264NVENC, "hevc_nvenc":
		switch preset {
		case EncoderPresetLowLatency:
			args = append(setFlagAfter(args, encoderAt, "-preset", "p2"), "-tune", "ll")
		case EncoderPresetBalanced:
			args = setFlagAfter(args, encoderAt, "-preset", "p4")
		}
	}
	return args
}

func lastFlagIndex(args []string, flag string) int {
	for i := len(args) - 1; i >= 0; i-- {
		if args[i] == flag {
			return i
		}
	}
	return -1
}

// setFlagAfter sets flag's value in the arguments after index from, or
// appends the flag when it is not there.
func setFlagAfter(args []string, from int, flag, value string) []string {
	for i := from + 1; i+1 < len(args); i++ {
		if args[i] == flag {
			args[i+1] = value
			return args
		}
	}
	return append(args, flag, value)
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
