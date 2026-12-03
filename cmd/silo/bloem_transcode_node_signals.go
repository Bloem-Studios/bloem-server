package main

import (
	"net/http"

	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/transcodenode"
)

// bloemStandaloneHandler wraps a standalone server's handler. A transcode node
// keeps no storage trouble state, so its segment responses tell the relaying
// core when the encoder stalled on its input (playback.ReportStalledInput), and
// the core corroborates the signal (2026-12-02 storage fallback). Other modes
// are served unchanged.
func bloemStandaloneHandler(mode string, handler http.Handler) http.Handler {
	if mode != transcodenode.Mode {
		return handler
	}
	return playback.ReportStalledInput(handler)
}
