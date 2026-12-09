package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Silo-Server/silo-server/internal/access"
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
	scope, _ := access.GetScope(r.Context())
	resolved, err := h.catalog.Resolve(r.Context(), bookcatalog.Viewer{UserID: v.UserID, ProfileID: v.ProfileID, OrganizationID: v.OrganizationID, Scope: scope}, in.CatalogResultID)
	switch {
	case errors.Is(err, bookcatalog.ErrResultExpired), errors.Is(err, bookcatalog.ErrDisabled), errors.Is(err, bookcatalog.ErrNotFound):
		return expired()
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
	in.Title = resolved.Result.Title
	in.Author = strings.Join(resolved.Result.Authors, ", ")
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
