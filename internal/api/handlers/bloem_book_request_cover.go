package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/imagecache"
)

// BookCoverFetcher downloads an outside cover. Silo's imagecache.RemoteFetcher
// satisfies it.
type BookCoverFetcher interface {
	Fetch(ctx context.Context, key, rawURL string) (imagecache.RemoteImage, error)
}

// SetCoverFetcher sets what downloads the covers requests kept.
func (h *BloemBookRequestsHandler) SetCoverFetcher(f BookCoverFetcher) {
	if h == nil {
		return
	}
	h.covers = f
	if h.ebooks != nil {
		h.ebooks.covers = f
	}
}

// bookRequestCoverSource is implemented by the request services that keep covers.
type bookRequestCoverSource interface {
	CoverURL(context.Context, bookrequests.Viewer, string) (string, error)
}

// HandleCover serves the cover of the viewer's own request.
func (h *BloemBookRequestsHandler) HandleCover(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	h.serveCover(w, r, v)
}

// HandleAdminCover serves the cover of a request in the administrator's
// organization, with the authority HandleAdminList uses.
func (h *BloemBookRequestsHandler) HandleAdminCover(w http.ResponseWriter, r *http.Request) {
	t, ok := requireBloemOrganizationContext(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	h.serveCover(w, r, bookrequests.Viewer{UserID: t.AccountID, OrganizationID: t.OrganizationID, Admin: true})
}

func (h *BloemBookRequestsHandler) serveCover(w http.ResponseWriter, r *http.Request, v bookrequests.Viewer) {
	if h == nil || h.service == nil || h.covers == nil {
		h.unavailable(w)
		return
	}
	source, ok := h.service.(bookRequestCoverSource)
	if !ok {
		h.unavailable(w)
		return
	}
	id := chi.URLParam(r, "id")
	target, err := source.CoverURL(r.Context(), v, id)
	if err != nil || !bookcatalog.AllowedCoverURL(target) {
		if err != nil && !errors.Is(err, bookrequests.ErrNotFound) {
			h.writeRequestError(w, err)
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "Cover not found")
		return
	}
	h.writeCover(w, r, "book-request-cover:"+id, target)
}

// writeCover downloads an allowlisted cover and writes it with the headers
// every cover route shares.
func (h *BloemBookRequestsHandler) writeCover(w http.ResponseWriter, r *http.Request, fetchKey, target string) {
	image, err := h.covers.Fetch(r.Context(), fetchKey, target)
	switch {
	case errors.Is(err, imagecache.ErrRemoteBusy):
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Cover fetches are busy")
		return
	case err != nil:
		// A refused address, an upstream failure and a body that is not an
		// image all read the same, so the answer cannot map the network.
		if r.Context().Err() == nil {
			slog.InfoContext(r.Context(), "book cover fetch failed", slog.String("cover", fetchKey))
		}
		writeError(w, http.StatusNotFound, "not_found", "Cover not found")
		return
	}
	header := w.Header()
	header.Set("Content-Type", image.ContentType)
	header.Set("Content-Length", strconv.Itoa(len(image.Data)))
	header.Set("Cache-Control", "private, max-age=86400")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(image.Data)
}
