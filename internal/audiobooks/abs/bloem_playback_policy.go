package abs

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// Bloem's playback policy on the Audiobookshelf listener. A principal whose
// plan or group turns playback off (browse-only) still browses the catalog
// here, but no ABS route delivers audio to it: the file streams, the play
// start and the session-owner track and HLS routes all refuse. The /download
// variants keep their own download rules (serveFileDownload, checkDownload).
// See docs/architecture/bloem-browse-only-content-policy.md.

// errBloemPlaybackDenied is the session owner's refusal when the owner's
// current policy no longer allows playback.
var errBloemPlaybackDenied = errors.New("abs: playback not allowed by policy")

// bloemPlaybackRefused answers 403 when access denies playback on a route
// that streams audio, and reports whether it did. A /download path is left to
// the download rules.
func bloemPlaybackRefused(w http.ResponseWriter, r *http.Request, access catalog.AccessFilter) bool {
	if !access.PlaybackDenied || strings.HasSuffix(r.URL.Path, "/download") {
		return false
	}
	writeABSStatus(w, http.StatusForbidden)
	return true
}

// bloemOwnerPlaybackErr refuses a playback session whose owner's freshly
// resolved access denies playback.
func bloemOwnerPlaybackErr(access catalog.AccessFilter) error {
	if access.PlaybackDenied {
		return errBloemPlaybackDenied
	}
	return nil
}
