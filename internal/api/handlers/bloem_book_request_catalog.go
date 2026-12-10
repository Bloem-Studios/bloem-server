package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
)

// BookCatalog resolves a search result id into the book it names.
type BookCatalog interface {
	Resolve(ctx context.Context, v bookcatalog.Viewer, id string) (bookcatalog.Resolved, error)
}

// SetBookCatalog lets requests be made from catalog search results. Without
// it, a request that names a catalog result is answered as expired.
func (h *BloemBookRequestsHandler) SetBookCatalog(c BookCatalog) {
	if h == nil {
		return
	}
	h.catalog = c
	if h.ebooks != nil {
		h.ebooks.catalog = c
	}
}

// bookRequestReplayer is implemented by the request services that can answer a
// retried create without the catalog result it named.
type bookRequestReplayer interface {
	Replay(context.Context, bookrequests.Viewer, bookrequests.CreateInput, string) (bookrequests.Request, bool, error)
}

func (h *BloemBookRequestsHandler) wantedCatalogKind() bookcatalog.Kind {
	if h.requestKind() == "Ebook" {
		return bookcatalog.KindEbook
	}
	return bookcatalog.KindAudiobook
}

// applyCatalogResult replaces the client's title, author, ISBN and ASIN with
// the book the server resolved for in.CatalogResultID. The note stays. done is
// true when it has already written the response.
func (h *BloemBookRequestsHandler) applyCatalogResult(w http.ResponseWriter, r *http.Request, v bookrequests.Viewer, in bookrequests.CreateInput, key string) (bookrequests.CreateInput, bool) {
	// A retry of a create that already succeeded returns that request even when
	// the search result has since expired.
	if rep, ok := h.service.(bookRequestReplayer); ok && key != "" {
		prior, found, err := rep.Replay(r.Context(), v, in, key)
		if err != nil {
			h.writeRequestError(w, err)
			return in, true
		}
		if found {
			writeJSON(w, http.StatusOK, prior)
			return in, true
		}
	}
	expired := func() (bookrequests.CreateInput, bool) {
		writeError(w, http.StatusConflict, "catalog_result_expired", "That search result is no longer available; search again")
		return in, true
	}
	if h.catalog == nil {
		return expired()
	}
	// Resolve reuses the identifiers the detail sheet's resolve found, so the
	// request is filed with what the viewer saw, without asking the sources again.
	resolved, err := h.catalog.Resolve(r.Context(), catalogViewerOf(r, v), in.CatalogResultID)
	switch {
	case errors.Is(err, bookcatalog.ErrResultExpired), errors.Is(err, bookcatalog.ErrDisabled), errors.Is(err, bookcatalog.ErrNotFound):
		return expired()
	case errors.Is(err, bookcatalog.ErrRateLimited):
		h.writeCatalogError(w, r, err)
		return in, true
	case err != nil:
		if r.Context().Err() == nil {
			slog.WarnContext(r.Context(), "book request catalog resolve failed", slog.String("error", err.Error()))
		}
		h.unavailable(w)
		return in, true
	}
	if resolved.Result.Kind != h.wantedCatalogKind() {
		writeError(w, http.StatusBadRequest, "catalog_result_kind_mismatch", "That search result is for a different kind of book")
		return in, true
	}
	// Text from an outside source must not make the request invalid.
	in.Title = truncateUTF8(resolved.Result.Title, maxBookRequestFieldBytes)
	in.Author = truncateUTF8(strings.Join(resolved.Result.Authors, ", "), maxBookRequestFieldBytes)
	in.ISBN, in.ASIN = resolved.Result.ISBN, resolved.Result.ASIN
	if h.requestKind() == "Ebook" {
		in.ASIN = ""
	}
	cover := ""
	if bookcatalog.AllowedCoverURL(resolved.CoverSourceURL) {
		cover = resolved.CoverSourceURL
	}
	return in.WithCatalog(cover, resolved.Source), false
}

// maxBookRequestFieldBytes is the request service's limit on title and author.
const maxBookRequestFieldBytes = 500

// truncateUTF8 cuts s to at most n bytes at a rune boundary, dropping a
// trailing separator the cut leaves.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimRight(s[:n], ", ")
}
