package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
)

const (
	maxBookCatalogQueryLength = 200
	// maxBookCatalogPage is the last page a search answers; the service
	// keeps at most 120 results, 20 a page.
	maxBookCatalogPage = 6
)

// BookCatalogBrowser is what the catalog routes need from bookcatalog.Service.
type BookCatalogBrowser interface {
	BookCatalog
	Search(ctx context.Context, v bookcatalog.Viewer, kind bookcatalog.Kind, q string, page int) (bookcatalog.SearchResponse, error)
	Top(ctx context.Context, v bookcatalog.Viewer, kind bookcatalog.Kind) (bookcatalog.TopResponse, error)
	CoverSourceURL(ctx context.Context, key string) (string, error)
	Enabled(ctx context.Context) bool
}

// SetBookCatalogBrowser mounts the catalog routes' backing service. It also
// serves as the catalog that resolves results into requests.
func (h *BloemBookRequestsHandler) SetBookCatalogBrowser(b BookCatalogBrowser) {
	if h == nil {
		return
	}
	h.browser = b
	h.SetBookCatalog(b)
}

// HasBookCatalog reports whether the catalog routes have a service behind them.
func (h *BloemBookRequestsHandler) HasBookCatalog() bool { return h != nil && h.browser != nil }

// BookCatalogEnabled reports whether the catalog routes can answer, for the
// capability probe. It is false when no catalog is wired.
func (h *BloemBookRequestsHandler) BookCatalogEnabled(ctx context.Context) bool {
	if h == nil || h.browser == nil {
		return false
	}
	return h.browser.Enabled(ctx)
}

// catalogViewer runs the request handler's viewer checks and, for the ebook
// kind, the ebook lane's own authority check, so a profile the ebook lane
// refuses is refused the same way here.
func (h *BloemBookRequestsHandler) catalogViewer(w http.ResponseWriter, r *http.Request, kind string) (bookcatalog.Kind, bookcatalog.Viewer, bool) {
	v, ok := h.viewer(w, r)
	if !ok {
		return "", bookcatalog.Viewer{}, false
	}
	if h.browser == nil {
		h.unavailable(w)
		return "", bookcatalog.Viewer{}, false
	}
	var k bookcatalog.Kind
	switch kind {
	case string(bookcatalog.KindEbook):
		k = bookcatalog.KindEbook
		if !h.ebookCatalogAllowed(w, r, v) {
			return "", bookcatalog.Viewer{}, false
		}
	case string(bookcatalog.KindAudiobook):
		k = bookcatalog.KindAudiobook
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "kind must be ebook or audiobook")
		return "", bookcatalog.Viewer{}, false
	}
	return k, catalogViewerOf(r, v), true
}

// ebookCatalogAllowed applies the ebook lane's own authority check, so every
// catalog route agrees with the ebook request routes about who may use ebooks.
// It writes the refusal and returns false when the viewer may not.
func (h *BloemBookRequestsHandler) ebookCatalogAllowed(w http.ResponseWriter, r *http.Request, v bookrequests.Viewer) bool {
	lane := h.EbookRequests()
	if lane == nil || lane.service == nil {
		writeError(w, http.StatusNotFound, "not_found", "Ebook requests are unavailable")
		return false
	}
	if _, err := lane.service.Capability(r.Context(), v); err != nil {
		lane.writeRequestError(w, err)
		return false
	}
	return true
}

// catalogViewerOf turns the verified request viewer into the catalog's viewer.
// The browser's preferred language picks the edition of an ebook.
func catalogViewerOf(r *http.Request, v bookrequests.Viewer) bookcatalog.Viewer {
	scope, _ := access.GetScope(r.Context())
	return bookcatalog.Viewer{
		UserID: v.UserID, ProfileID: v.ProfileID, OrganizationID: v.OrganizationID, Scope: scope,
		Language: bookcatalog.ViewerLanguage(r.Header.Get("Accept-Language")),
	}
}

func (h *BloemBookRequestsHandler) writeCatalogError(w http.ResponseWriter, r *http.Request, err error) {
	var limited bookcatalog.RateLimitedError
	switch {
	case errors.As(err, &limited):
		seconds := int(math.Ceil(limited.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":       "rate_limit_exceeded",
			"message":     "Too many book lookups; try again shortly",
			"retry_after": seconds,
		})
	case errors.Is(err, bookcatalog.ErrDisabled):
		writeError(w, http.StatusNotFound, "not_found", "Book search is turned off")
	case errors.Is(err, bookcatalog.ErrResultExpired), errors.Is(err, bookcatalog.ErrNotFound):
		writeError(w, http.StatusConflict, "catalog_result_expired", "That search result is no longer available; search again")
	default:
		if r.Context().Err() == nil {
			slog.WarnContext(r.Context(), "book catalog failed", slog.String("error", err.Error()))
		}
		h.unavailable(w)
	}
}

// HandleSearch answers GET /book-catalog/search.
func (h *BloemBookRequestsHandler) HandleSearch(w http.ResponseWriter, r *http.Request) {
	kind, v, ok := h.catalogViewer(w, r, r.URL.Query().Get("kind"))
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	if utf8.RuneCountInString(q) > maxBookCatalogQueryLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "q must be at most 200 characters")
		return
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxBookCatalogPage {
			writeError(w, http.StatusBadRequest, "invalid_request", "page must be a number from 1 to 6")
			return
		}
		page = n
	}
	out, err := h.browser.Search(r.Context(), v, kind, q, page)
	if err != nil {
		h.writeCatalogError(w, r, err)
		return
	}
	if out.Results == nil {
		out.Results = []bookcatalog.Result{}
	}
	writeJSON(w, http.StatusOK, out)
}

// HandleTop answers GET /book-catalog/top.
func (h *BloemBookRequestsHandler) HandleTop(w http.ResponseWriter, r *http.Request) {
	kind, v, ok := h.catalogViewer(w, r, r.URL.Query().Get("kind"))
	if !ok {
		return
	}
	out, err := h.browser.Top(r.Context(), v, kind)
	if err != nil {
		h.writeCatalogError(w, r, err)
		return
	}
	if out.Sections == nil {
		out.Sections = []bookcatalog.TopSection{}
	}
	writeJSON(w, http.StatusOK, out)
}

// HandleResolve answers POST /book-catalog/resolve.
func (h *BloemBookRequestsHandler) HandleResolve(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if h.browser == nil {
		h.unavailable(w)
		return
	}
	var body struct {
		ResultID string `json:"result_id"`
	}
	if !readBookRequestBody(w, r, &body) {
		return
	}
	if body.ResultID == "" || len(body.ResultID) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_request", "result_id is required")
		return
	}
	resolved, err := h.browser.Resolve(r.Context(), catalogViewerOf(r, v), body.ResultID)
	if err != nil {
		h.writeCatalogError(w, r, err)
		return
	}
	// A result for the ebook lane obeys that lane's authority too.
	if resolved.Result.Kind == bookcatalog.KindEbook {
		if !h.ebookCatalogAllowed(w, r, v) {
			return
		}
	}
	enc, _ := json.Marshal(resolved.Result)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(enc, '\n'))
}

// HandleCatalogCover answers GET /book-catalog/covers/{key}.
func (h *BloemBookRequestsHandler) HandleCatalogCover(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.viewer(w, r); !ok {
		return
	}
	if h.browser == nil {
		h.unavailable(w)
		return
	}
	if !h.browser.Enabled(r.Context()) {
		writeError(w, http.StatusNotFound, "not_found", "Cover not found")
		return
	}
	if h.covers == nil {
		h.unavailable(w)
		return
	}
	key := chi.URLParam(r, "key")
	target, err := h.browser.CoverSourceURL(r.Context(), key)
	if err != nil || !bookcatalog.AllowedCoverURL(target) {
		writeError(w, http.StatusNotFound, "not_found", "Cover not found")
		return
	}
	h.writeCover(w, r, "book-catalog-cover:"+key, target)
}
