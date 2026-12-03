package apiv2

import (
	"net/http"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
)

// TypePlaybackSourceUnavailable: the media file's storage is temporarily
// unavailable, so a playback start, replan or sidecar read could not reach
// it. Retry after Retry-After; the file has not been marked missing. Bloem's
// playback answers it (bloem_storage_preflight.go in the handlers package),
// which a client tells apart from a dependency of the server being down.
var TypePlaybackSourceUnavailable = ProblemType{handlers.PlaybackCodeSourceUnavailable, http.StatusServiceUnavailable, "Source unavailable"}

// The type joins the shared catalog from Bloem's file, so Silo's problem.go
// keeps its bytes. It is never a status default: dependency_unavailable is
// declared first for 503 and stays the default whichever init runs first.
func init() { catalog = append(catalog, TypePlaybackSourceUnavailable) }
