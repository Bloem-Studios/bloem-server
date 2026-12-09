package jellycompat

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/models"
)

// A compat play session names a source, not a standing library entitlement:
// once the viewer's organization loses the library, or the scope cannot be
// resolved (a suspended organization), the next request on the same play
// session is refused, ranged requests included.
func TestBloemCompatPlaySessionFollowsCurrentLibraryScope(t *testing.T) {
	handler, encodedID, body := newStaticDirectPlayHandler(t)
	resolver := handler.fileResolver.(testCompatFileResolver)
	file := *resolver.file
	file.MediaFolderID = 7
	handler.fileResolver = testCompatFileResolver{file: &file}
	scope := &stubScopeResolver{scope: access.Scope{AllowedLibraryIDs: []int{7}, PlaybackAllowed: true}}
	handler.ScopeResolver = scope

	const query = "Static=true&PlaySessionId=client-play-1"
	rec := serveStaticStream(handler, encodedID, query)
	if rec.Code != http.StatusOK || rec.Body.String() != body {
		t.Fatalf("entitled stream: status=%d body=%q, want 200 with the file", rec.Code, rec.Body.String())
	}

	// The organization loses library 7.
	scope.scope = access.Scope{AllowedLibraryIDs: []int{8}, PlaybackAllowed: true}
	rec = serveStaticStream(handler, encodedID, query)
	if rec.Code != http.StatusNotFound || rec.Body.String() == body {
		t.Fatalf("after revocation: status=%d body=%q, want 404 without the file", rec.Code, rec.Body.String())
	}

	// A library the viewer has disabled is refused the same way.
	scope.scope = access.Scope{DisabledLibraryIDs: []int{7}, PlaybackAllowed: true}
	if rec = serveStaticStream(handler, encodedID, query); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled library: status=%d, want 404", rec.Code)
	}

	// The scope cannot be resolved: retryable, never the file.
	scope.scope, scope.err = access.Scope{}, errors.New("organization suspended")
	if rec = serveStaticStream(handler, encodedID, query); rec.Code != http.StatusServiceUnavailable || rec.Body.String() == body {
		t.Fatalf("unresolvable scope: status=%d body=%q, want 503", rec.Code, rec.Body.String())
	}
}

func TestBloemSourceAllowedNowWithoutScopeResolverPasses(t *testing.T) {
	h := &PlaybackHandler{fileResolver: testCompatFileResolver{file: &models.MediaFile{ID: 1, MediaFolderID: 9}}}
	if !h.bloemSourceAllowedNow(nil, nil, &Session{}, 1) {
		t.Fatal("a handler without Bloem's scope resolver refused a source")
	}
}
