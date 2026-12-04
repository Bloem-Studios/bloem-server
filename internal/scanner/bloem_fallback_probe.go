package scanner

import "github.com/Silo-Server/silo-server/internal/fallbackroots"

// bloemScanSkipsPacketScan reports whether probeMediaFile returns a file's
// header probe without scanning every video packet for a duration the
// header leaves out: the scan's probe (readFrameSideData, which only
// ProbeFile and probeFileWithin set, the probes a library scan runs) of a
// file under a fallback root. That scan reads the whole file from storage
// where every read costs. Playback's repair probe (probeFileStreamsOnly) of a
// copy being played still measures it, and so stores the duration the scan
// could not.
func bloemScanSkipsPacketScan(readFrameSideData bool, filePath string) bool {
	return readFrameSideData && fallbackroots.SkipsBackgroundReads(filePath)
}

// bloemScanSkipsDurationRepair reports whether a scan leaves alone a file
// under a fallback root whose stored probe lacks only a duration: its probe
// would skip the packet scan again (bloemScanSkipsPacketScan), so probing it
// on every scan would read its header again and fill nothing. Any other gap
// is still repaired. With no fallback root it is false.
func bloemScanSkipsDurationRepair(existing *scanStateFile) bool {
	if existing == nil || existing.Duration > 0 || !fallbackroots.SkipsBackgroundReads(existing.FilePath) {
		return false
	}
	// A probe newer than the legacy duration fix never needs that repair, so
	// a plausible positive duration stands in for the unknown one (using a
	// file-size-scaled floor avoids VideoDurationImplausible on legacy probes).
	probed := *existing
	probed.Duration = max(3600, int(existing.FileSize/(250*1024)))
	return !needsCriticalProbeRepairScanState(&probed)
}
