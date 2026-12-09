package jellycompat

import (
	"log/slog"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/logredact"
)

// bloemSourceAllowedNow is Bloem's delivery boundary on the Jellyfin
// listener's media routes (progressive streams, HLS master and child
// playlists, segments and subtitles). A compat play session names a source;
// it does not preserve the library entitlement it was negotiated under. Each
// request therefore resolves the viewer's current, organization-bounded scope
// and refuses a source file whose library is outside it, so a library an
// organization loses, or a suspended organization, stops the next request
// (docs/architecture/delivery-boundary-enforcement.md).
//
// It answers 404 when the file is outside the scope and the retryable 503 when
// the scope or the file cannot be read, and reports whether the request may
// continue. Without a scope resolver (wiring without Bloem's policy) every
// source passes. Trickplay and attachments already read the item under the
// current access filter on each request.
func (h *PlaybackHandler) bloemSourceAllowedNow(w http.ResponseWriter, r *http.Request, session *Session, fileID int) bool {
	if h == nil || h.ScopeResolver == nil || session == nil {
		return true
	}
	scope, err := h.ScopeResolver.Resolve(r.Context(), compatScopeInput(session.StreamAppUserID, session.ProfileID))
	if err != nil {
		if r.Context().Err() == nil {
			slog.WarnContext(r.Context(), "jellycompat: viewer scope unavailable for media request; answering 503", "component", "jellycompat",
				"path", redactHLSPlaySessionID(r.URL.Path), "user_id", session.StreamAppUserID, "error", logredact.SanitizeText(err.Error()))
		}
		writeSessionCheckUnavailable(w)
		return false
	}
	if scope.AllowedLibraryIDs == nil && len(scope.DisabledLibraryIDs) == 0 {
		return true
	}
	if h.fileResolver == nil {
		writeError(w, http.StatusNotFound, "NotFound", "Playback session not found")
		return false
	}
	file, err := h.fileResolver.GetByID(r.Context(), fileID)
	if err != nil {
		writeCompatFileLookupError(w, r, fileID, err)
		return false
	}
	if !catalog.FileAllowedByLibraryScope(file, scope.AllowedLibraryIDs, scope.DisabledLibraryIDs) {
		writeError(w, http.StatusNotFound, "NotFound", "Playback session not found")
		return false
	}
	return true
}
