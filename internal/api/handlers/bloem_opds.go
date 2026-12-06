package handlers

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

const (
	opdsFeedContentType   = "application/atom+xml;profile=opds-catalog;kind=acquisition;charset=utf-8"
	opdsNamespaceDC       = "http://purl.org/dc/terms/"
	opdsNamespaceOpenSrch = "http://a9.com/-/spec/opensearch/1.1/"
	opdsRelSelf           = "self"
	opdsRelStart          = "start"
	opdsRelNext           = "next"
	opdsRelPrevious       = "previous"
	opdsRelSortNew        = "http://opds-spec.org/sort/new"
	opdsRelAcquisition    = "http://opds-spec.org/acquisition"
	opdsRelImage          = "http://opds-spec.org/image"
	opdsRelImageThumbnail = "http://opds-spec.org/image/thumbnail"
	opdsDefaultLimit      = 50
	opdsMaxLimit          = 100
	opdsMaxFilenameLen    = 120
)

// OPDSBrowseSource lists accessible ebook items for the viewer's OPDS feed.
type OPDSBrowseSource interface {
	Browse(ctx context.Context, filters catalog.BrowseFilters) (*catalog.BrowseResult, error)
}

// OPDSFileLister lists catalog media files attached to an ebook item.
type OPDSFileLister interface {
	GetByContentID(ctx context.Context, contentID string) ([]*models.MediaFile, error)
}

// OPDSEbookServer enforces ebook reader authorization and streams local or
// native-storage ebook bytes.
type OPDSEbookServer interface {
	ResolveReaderFile(ctx context.Context, contentID string, fileID int, filter catalog.AccessFilter) (*models.MediaFile, error)
	ServeReaderFile(w http.ResponseWriter, r *http.Request, file *models.MediaFile) error
}

// BloemOPDSHandler serves the personal OPDS 1.2 acquisition feed and
// clean-filename ebook exports on Bloem's native client surface.
type BloemOPDSHandler struct {
	browse OPDSBrowseSource
	items  ImageItemLookup
	files  OPDSFileLister
	ebooks OPDSEbookServer
	images catalog.ImageResolver
	now    func() time.Time
}

// NewBloemOPDSHandler creates a BloemOPDSHandler backed by the catalog browse
// repository, item lookup, file repository, and native ebook file service.
func NewBloemOPDSHandler(
	browse OPDSBrowseSource,
	items ImageItemLookup,
	files OPDSFileLister,
	ebooks OPDSEbookServer,
) *BloemOPDSHandler {
	return &BloemOPDSHandler{
		browse: browse,
		items:  items,
		files:  files,
		ebooks: ebooks,
		now:    time.Now,
	}
}

// WithImageResolver configures an optional catalog image resolver so stored
// artwork keys and native-storage covers resolve to signed /api/v2/artwork/...
// or presigned cover URLs in OPDS entries.
func (h *BloemOPDSHandler) WithImageResolver(images catalog.ImageResolver) *BloemOPDSHandler {
	if h != nil {
		h.images = images
	}
	return h
}

type opdsAuthor struct {
	Name string `xml:"name"`
}

type opdsFeed struct {
	XMLName         xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	XMLNS           string      `xml:"xmlns:dc,attr"`
	XMLNSOpenSearch string      `xml:"xmlns:opensearch,attr"`
	ID              string      `xml:"id"`
	Title           string      `xml:"title"`
	Updated         string      `xml:"updated"`
	Author          *opdsAuthor `xml:"author,omitempty"`
	TotalResults    int         `xml:"opensearch:totalResults"`
	ItemsPerPage    int         `xml:"opensearch:itemsPerPage"`
	StartIndex      int         `xml:"opensearch:startIndex"`
	Links           []opdsLink  `xml:"link"`
	Entries         []opdsEntry `xml:"entry"`
}

type opdsLink struct {
	Rel   string `xml:"rel,attr"`
	Href  string `xml:"href,attr"`
	Type  string `xml:"type,attr,omitempty"`
	Title string `xml:"title,attr,omitempty"`
}

type opdsCategory struct {
	Term  string `xml:"term,attr"`
	Label string `xml:"label,attr,omitempty"`
}

type opdsEntry struct {
	ID         string         `xml:"id"`
	Title      string         `xml:"title"`
	Updated    string         `xml:"updated"`
	Issued     string         `xml:"dc:issued,omitempty"`
	Language   string         `xml:"dc:language,omitempty"`
	Summary    string         `xml:"summary,omitempty"`
	Categories []opdsCategory `xml:"category,omitempty"`
	Links      []opdsLink     `xml:"link"`
}

// HandleOPDSFeed handles GET /api/bloem/v2/opds.
func (h *BloemOPDSHandler) HandleOPDSFeed(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.browse == nil || h.files == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "OPDS catalog is not available")
		return
	}
	filter := BloemContentAccessFilter(r.Context(), requestAccessFilter(r))
	if filter.DownloadDenied || filter.PlaybackDenied {
		writeError(w, http.StatusForbidden, "download_forbidden", "Ebook export is not permitted for this profile")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := parseOPDSLimit(r.URL.Query().Get("limit"))
	offset := parseOPDSOffset(r.URL.Query().Get("offset"))

	result, err := h.browse.Browse(r.Context(), catalog.BrowseFilters{
		Type:               "ebook",
		UserID:             filter.UserID,
		ProfileID:          filter.ProfileID,
		LibraryIDs:         filter.AllowedLibraryIDs,
		DisabledLibraryIDs: filter.DisabledLibraryIDs,
		MaturityLimits:     filter.MaturityLimits,
		SearchTerm:         q,
		Sort:               catalog.BrowseSortCreatedAt,
		Order:              catalog.BrowseOrderDescending,
		Limit:              limit,
		Offset:             offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load ebooks")
		return
	}

	feed := h.buildOPDSFeed(r.Context(), result, filter, q, limit, offset)
	encoded, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to encode OPDS catalog")
		return
	}

	w.Header().Set("Content-Type", opdsFeedContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(encoded)
	_, _ = w.Write([]byte("\n"))
}

// HandleExportEbook handles GET and HEAD /api/bloem/v2/ebooks/{content_id}/export.
func (h *BloemOPDSHandler) HandleExportEbook(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.ebooks == nil || h.files == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Ebook export is not available")
		return
	}
	contentID := strings.TrimSpace(chi.URLParam(r, "content_id"))
	if contentID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "content_id is required")
		return
	}
	fileID, err := parseOptionalPositiveInt(r.URL.Query().Get("file_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "file_id must be a positive integer")
		return
	}
	filter := BloemContentAccessFilter(r.Context(), requestAccessFilter(r))
	if filter.DownloadDenied || filter.PlaybackDenied {
		writeError(w, http.StatusForbidden, "download_forbidden", "Ebook export is not permitted for this profile")
		return
	}
	if fileID == 0 {
		fileID, err = h.defaultExportFileID(r.Context(), contentID, filter)
		if err != nil {
			writeOPDSExportError(w, err)
			return
		}
	}
	file, err := h.ebooks.ResolveReaderFile(r.Context(), contentID, fileID, filter)
	if err != nil {
		writeOPDSExportError(w, err)
		return
	}
	filename := h.cleanExportFilename(r.Context(), contentID, file)
	writer := &exportAttachmentWriter{
		ResponseWriter: w,
		disposition:    attachmentContentDisposition(filename),
	}
	if err := h.ebooks.ServeReaderFile(writer, r, file); err != nil {
		writeOPDSExportError(w, err)
	}
}

func (h *BloemOPDSHandler) buildOPDSFeed(
	ctx context.Context,
	result *catalog.BrowseResult,
	filter catalog.AccessFilter,
	q string,
	limit, offset int,
) opdsFeed {
	updated := h.currentTime().UTC()
	entries := make([]opdsEntry, 0)
	total := 0
	if result != nil {
		total = max(0, result.Total)
		covers := h.resolveOPDSCovers(ctx, result.Items)
		for _, item := range result.Items {
			cover := opdsCoverURLs{}
			if item != nil {
				cover = covers[strings.TrimSpace(item.PosterPath)]
			}
			entry, ok := h.buildOPDSEntry(ctx, item, filter, updated, cover)
			if !ok {
				continue
			}
			entries = append(entries, entry)
		}
	}
	links := []opdsLink{
		{Rel: opdsRelSelf, Href: opdsFeedHref(q, limit, offset), Type: opdsFeedContentType},
		{Rel: opdsRelStart, Href: NativeAPIPrefix + "/opds", Type: opdsFeedContentType},
		{Rel: opdsRelSortNew, Href: NativeAPIPrefix + "/opds", Type: opdsFeedContentType},
	}
	if offset > 0 {
		prevOffset := max(0, offset-limit)
		links = append(links, opdsLink{Rel: opdsRelPrevious, Href: opdsFeedHref(q, limit, prevOffset), Type: opdsFeedContentType})
	}
	if offset+limit < total {
		links = append(links, opdsLink{Rel: opdsRelNext, Href: opdsFeedHref(q, limit, offset+limit), Type: opdsFeedContentType})
	}
	return opdsFeed{
		XMLNS:           opdsNamespaceDC,
		XMLNSOpenSearch: opdsNamespaceOpenSrch,
		ID:              "urn:bloem:opds:ebooks",
		Title:           "Bloem Ebooks",
		Updated:         updated.Format(time.RFC3339),
		Author:          &opdsAuthor{Name: "Bloem"},
		TotalResults:    total,
		ItemsPerPage:    limit,
		StartIndex:      offset + 1,
		Links:           links,
		Entries:         entries,
	}
}

func (h *BloemOPDSHandler) buildOPDSEntry(
	ctx context.Context,
	item *models.MediaItem,
	filter catalog.AccessFilter,
	fallbackTime time.Time,
	cover opdsCoverURLs,
) (opdsEntry, bool) {
	if item == nil || strings.TrimSpace(item.ContentID) == "" {
		return opdsEntry{}, false
	}
	files, err := h.files.GetByContentID(ctx, item.ContentID)
	if err != nil {
		return opdsEntry{}, false
	}
	accessible := orderedExportFiles(catalog.FilterMediaFilesByAccess(files, filter))
	if len(accessible) == 0 {
		return opdsEntry{}, false
	}
	links := make([]opdsLink, 0, len(accessible)+2)
	for _, f := range accessible {
		format := ebookReaderFormat(f.FilePath, f.Container)
		links = append(links, opdsLink{
			Rel:   opdsRelAcquisition,
			Href:  fmt.Sprintf("%s/ebooks/%s/export?file_id=%d", NativeAPIPrefix, url.PathEscape(item.ContentID), f.ID),
			Type:  ebookMimeType(f.FilePath, f.Container),
			Title: strings.ToUpper(format),
		})
	}
	links = append(links, opdsCoverLinks(cover)...)
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = item.CreatedAt
	}
	if updatedAt.IsZero() {
		updatedAt = fallbackTime
	}
	categories := make([]opdsCategory, 0, len(item.Genres))
	for _, g := range item.Genres {
		trimmed := strings.TrimSpace(g)
		if trimmed != "" {
			categories = append(categories, opdsCategory{Term: trimmed, Label: trimmed})
		}
	}
	issued := ""
	if item.Year > 0 {
		issued = strconv.Itoa(item.Year)
	}
	language := strings.TrimSpace(item.DefaultMetadataLanguage)
	if language == "" {
		language = strings.TrimSpace(item.OriginalLanguage)
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = item.ContentID
	}
	return opdsEntry{
		ID:         "urn:bloem:ebook:" + item.ContentID,
		Title:      title,
		Updated:    updatedAt.UTC().Format(time.RFC3339),
		Issued:     issued,
		Language:   language,
		Summary:    strings.TrimSpace(item.Overview),
		Categories: categories,
		Links:      links,
	}, true
}

type opdsCoverURLs struct {
	full  string
	thumb string
}

func (h *BloemOPDSHandler) resolveOPDSCovers(ctx context.Context, items []*models.MediaItem) map[string]opdsCoverURLs {
	rawPaths := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		raw := strings.TrimSpace(item.PosterPath)
		if raw != "" && raw != "-" {
			rawPaths = append(rawPaths, raw)
		}
	}
	uniqueRaw := uniqueOPDSPaths(rawPaths)
	if len(uniqueRaw) == 0 {
		return nil
	}
	var resolvedFull, resolvedThumb map[string]string
	if h.images != nil {
		fullKeys := make([]string, 0, len(uniqueRaw))
		thumbKeys := make([]string, 0, len(uniqueRaw))
		for _, raw := range uniqueRaw {
			fullKeys = append(fullKeys, featuredPosterPath(raw))
			thumbKeys = append(thumbKeys, cardThumbnailPath(raw))
		}
		resolvedFull = h.images.ResolveImageURLs(ctx, uniqueOPDSPaths(fullKeys), "featured")
		resolvedThumb = h.images.ResolveImageURLs(ctx, uniqueOPDSPaths(thumbKeys), "card")
	}
	covers := make(map[string]opdsCoverURLs, len(uniqueRaw))
	for _, raw := range uniqueRaw {
		fullURL := strings.TrimSpace(resolvedFull[featuredPosterPath(raw)])
		thumbURL := strings.TrimSpace(resolvedThumb[cardThumbnailPath(raw)])
		if fullURL == "" {
			fullURL = thumbURL
		}
		if fullURL == "" {
			fullURL = directOPDSCoverURL(raw)
		}
		if thumbURL == "" {
			thumbURL = fullURL
		}
		if fullURL != "" {
			covers[raw] = opdsCoverURLs{full: fullURL, thumb: thumbURL}
		}
	}
	return covers
}

func opdsCoverLinks(cover opdsCoverURLs) []opdsLink {
	if cover.full == "" {
		return nil
	}
	thumb := cover.thumb
	if thumb == "" {
		thumb = cover.full
	}
	return []opdsLink{
		{Rel: opdsRelImage, Href: cover.full, Type: opdsCoverMimeType(cover.full)},
		{Rel: opdsRelImageThumbnail, Href: thumb, Type: opdsCoverMimeType(thumb)},
	}
}

func uniqueOPDSPaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func directOPDSCoverURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" {
		return ""
	}
	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return trimmed
	}
	return ""
}

func opdsCoverMimeType(rawURL string) string {
	clean := rawURL
	if idx := strings.IndexAny(clean, "?#"); idx >= 0 {
		clean = clean[:idx]
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

func (h *BloemOPDSHandler) defaultExportFileID(ctx context.Context, contentID string, filter catalog.AccessFilter) (int, error) {
	files, err := h.files.GetByContentID(ctx, contentID)
	if err != nil {
		return 0, err
	}
	preferred := preferredEbookReadFile(catalog.FilterMediaFilesByAccess(files, filter))
	if preferred == nil {
		return 0, catalog.ErrItemNotFound
	}
	return preferred.ID, nil
}

func (h *BloemOPDSHandler) cleanExportFilename(ctx context.Context, contentID string, file *models.MediaFile) string {
	base := ""
	if h.items != nil {
		if item, err := h.items.GetByID(ctx, contentID); err == nil && item != nil {
			base = sanitizeExportStem(item.Title)
		}
	}
	if base == "" {
		base = sanitizeExportStem(contentID)
	}
	if base == "" {
		base = "ebook"
	}
	ext := ebookReaderFormat(file.FilePath, file.Container)
	if ext == "" {
		return base
	}
	return base + "." + ext
}

func (h *BloemOPDSHandler) currentTime() time.Time {
	if h != nil && h.now != nil {
		return h.now()
	}
	return time.Now()
}

func orderedExportFiles(files []*models.MediaFile) []*models.MediaFile {
	epubs := make([]*models.MediaFile, 0, len(files))
	others := make([]*models.MediaFile, 0, len(files))
	for _, f := range files {
		if !isEbookFile(f) {
			continue
		}
		if ebookReaderFormat(f.FilePath, f.Container) == "epub" {
			epubs = append(epubs, f)
		} else {
			others = append(others, f)
		}
	}
	return append(epubs, others...)
}

func sanitizeExportStem(raw string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		default:
			if unicode.IsSpace(r) {
				if !prevSpace {
					b.WriteByte(' ')
					prevSpace = true
				}
			} else {
				b.WriteRune(r)
				prevSpace = false
			}
		}
	}
	cleaned := strings.Trim(b.String(), " .")
	runes := []rune(cleaned)
	if len(runes) > opdsMaxFilenameLen {
		cleaned = strings.TrimRight(string(runes[:opdsMaxFilenameLen]), " .")
	}
	return cleaned
}

func attachmentContentDisposition(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		name = "ebook"
	}
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name}); disposition != "" {
		return disposition
	}
	return `attachment; filename="ebook"`
}

func opdsFeedHref(q string, limit, offset int) string {
	params := url.Values{}
	if q != "" {
		params.Set("q", q)
	}
	if limit != opdsDefaultLimit {
		params.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	if encoded := params.Encode(); encoded != "" {
		return NativeAPIPrefix + "/opds?" + encoded
	}
	return NativeAPIPrefix + "/opds"
}

func parseOPDSLimit(raw string) int {
	if raw == "" {
		return opdsDefaultLimit
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return opdsDefaultLimit
	}
	return min(n, opdsMaxLimit)
}

func parseOPDSOffset(raw string) int {
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func parseOptionalPositiveInt(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return 0, errors.New("invalid positive integer")
	}
	return n, nil
}

func writeOPDSExportError(w http.ResponseWriter, err error) {
	if errors.Is(err, catalog.ErrItemNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Ebook not found")
		return
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		code := apiErr.Code
		if code == "" {
			code = "error"
		}
		writeError(w, apiErr.Status, code, apiErr.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal_error", "Failed to export ebook")
}

// exportAttachmentWriter rewrites Content-Disposition to attachment on
// successful ebook delivery while preserving rolling-deadline unwrapping.
type exportAttachmentWriter struct {
	http.ResponseWriter
	disposition string
	wroteHeader bool
}

func (w *exportAttachmentWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.wroteHeader = true
		if (code >= http.StatusOK && code < http.StatusMultipleChoices) || code == http.StatusNotModified {
			w.Header().Set("Content-Disposition", w.disposition)
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *exportAttachmentWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *exportAttachmentWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
