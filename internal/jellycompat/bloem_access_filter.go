package jellycompat

import (
	"context"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// NewBloemScopeAccessFilter is NewScopeAccessFilter with Bloem's transport
// policy: the filter also carries the scope's playback and download denials
// (catalog.BloemTransportDenials), which are not catalog predicates, so a
// browse-only viewer still browses. A scope that cannot be resolved denies
// both, as it already denies every library.
//
// Within a compat request the scope is resolved once (rememberRequestScope),
// so reading it again for the denials costs nothing.
func NewBloemScopeAccessFilter(resolver ScopeResolver) AccessFilterResolver {
	base := NewScopeAccessFilter(resolver)
	resolver = rememberRequestScope(resolver)
	return func(ctx context.Context, userID int, profileID string) catalog.AccessFilter {
		filter := base(ctx, userID, profileID)
		if resolver == nil {
			return filter
		}
		scope, err := resolver.Resolve(ctx, compatScopeInput(userID, profileID))
		filter.PlaybackDenied = err != nil || !scope.PlaybackAllowed
		filter.DownloadDenied = err != nil || !scope.DownloadAllowed
		return filter
	}
}

// bloemCompatPlaybackRefused answers 403 when the viewer's access filter
// denies playback, before a compat door looks anything up or writes a byte,
// and reports whether it did. Without a filter resolver (wiring without
// Bloem's policy) nothing is refused.
func bloemCompatPlaybackRefused(w http.ResponseWriter, r *http.Request, filter AccessFilterResolver, session *Session) bool {
	if filter == nil || session == nil {
		return false
	}
	if !filter(r.Context(), session.StreamAppUserID, session.ProfileID).PlaybackDenied {
		return false
	}
	writeError(w, http.StatusForbidden, "PlaybackNotAllowed", "Playback denied by server policy")
	return true
}
