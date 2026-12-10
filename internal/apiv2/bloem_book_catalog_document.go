package apiv2

import (
	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/bookcatalog"
)

type BloemBookCatalogSearchInput struct {
	BloemBookRequestViewerInput
	Kind string `query:"kind" enum:"ebook,audiobook" required:"true" doc:"Which request lane the viewer is searching for."`
	Q    string `query:"q" maxLength:"200" doc:"Title, author or identifier to look for. Under 3 characters (after trimming) answers an empty list without searching and without counting toward the rate limit."`
	Page int    `query:"page" minimum:"1" maximum:"6" default:"1" doc:"Which page of 20 results to answer; has_more says whether the next page has any. Every page counts toward the rate limit."`
}
type BloemBookCatalogTopInput struct {
	BloemBookRequestViewerInput
	Kind string `query:"kind" enum:"ebook,audiobook" required:"true" doc:"Which request lane the viewer is browsing for."`
}
type BloemBookCatalogResolveInput struct {
	BloemBookRequestViewerInput
	Body struct {
		ResultID string `json:"result_id" minLength:"1" maxLength:"128" doc:"The result_id of a search or top-books result."`
	}
}
type BloemBookCatalogCoverInput struct {
	BloemBookRequestViewerInput
	Key string `path:"key" doc:"The opaque key from a result's cover_url."`
}
type BloemBookRequestCoverInput struct {
	BloemBookRequestViewerInput
	ID string `path:"id" format:"uuid"`
}
type BloemBookRequestAdminCoverInput struct {
	ID string `path:"id" format:"uuid"`
}
type BloemBookCatalogSearchOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         bookcatalog.SearchResponse
}
type BloemBookCatalogTopOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         bookcatalog.TopResponse
}
type BloemBookCatalogResolveOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         bookcatalog.Result
}

const bloemBookCatalogRule = "The catalog searches outside book catalogs (Apple Books, Audible and Open Library) for the viewer and never sends the viewer's identity to them. Results carry opaque result_id and cover_url values: the browser never receives an outside address, and covers are served by Bloem. A result id and its cover key stay valid as long as the list they came from stays cached: 10 minutes for search and 15 minutes for popular here. Charts and trending hold public data only, so their lists and result ids are shared by every viewer for 6 hours, and an id stays valid at least 30 minutes after it is shown. Ebook results carry no ISBN: the resolve route picks the edition. marks.in_library names a book the viewer's profile can open; marks.requested_here says an open request in the viewer's organization has one of the book's ISBNs or ASIN, or the same title and first author, and never says who asked; marks.requested_by_you is the viewer's own open request. Searching is limited to 30 searches per minute per account. The platform setting bloem.book_catalog.enabled turns the catalog off, after which these routes answer 404 and book_catalog_search_v1 is no longer advertised. Responses are private and no-store."

func bloemBookCatalogLane(extra map[int]string) map[int]string {
	return bloemRequestDocMerge(map[int]string{
		403: "request_forbidden: kind=ebook for a profile whose organization cannot use the ebook lane (ebook requests are limited to the default organization), the same answer as the ebook request routes.",
		404: "not_found: the catalog is turned off, or kind=ebook was asked where the ebook lane is not mounted.",
	}, extra)
}

func registerBloemBookCatalogDocument(reg *Registry) {
	search := bloemChiDocumentOp(reg, "GET", "/book-catalog/search", "searchBloemBookCatalog", "requests", "Search outside catalogs for a book to request.", "bearerAuth", 200)
	search.Description = bloemBookCatalogRule + " Results are merged across sources, ranked by how well their title and authors match q (tolerating typos), how high and in how many sources they were found, and how popular they are at their source, and kept as one list of at most 120, answered 20 a page. Later pages of the same q come from that list while it is cached. A source that fails or answers too slowly is skipped, and a list missing its results is kept for one minute only; sources_failed is true only when every source failed and nothing was found."
	bloemRequestDocViewer(reg, &search, bloemBookCatalogLane(map[int]string{
		400: "invalid_request: kind is not ebook or audiobook, or q is longer than 200 characters.",
	}), "the account made more than 30 searches in a minute; the Retry-After header gives the seconds to wait (rounded up) and the body repeats them as retry_after (rate_limit_exceeded);")
	registerBloemChiDocument[BloemBookCatalogSearchInput, BloemBookCatalogSearchOutput](reg, search)

	top := bloemChiDocumentOp(reg, "GET", "/book-catalog/top", "getBloemBookCatalogTop", "requests", "List top books to request, by section.", "bearerAuth", 200)
	top.Description = bloemBookCatalogRule + " Sections are charts (the store's current top list), trending (Open Library) and popular_here (books at least 3 different accounts in the viewer's organization asked for in the last 90 days or read or listened to in the last 30 days; it never crosses organizations). A section that is empty or failed is left out."
	bloemRequestDocViewer(reg, &top, bloemBookCatalogLane(map[int]string{
		400: "invalid_request: kind is not ebook or audiobook.",
	}), "")
	registerBloemChiDocument[BloemBookCatalogTopInput, BloemBookCatalogTopOutput](reg, top)

	resolve := bloemChiDocumentOp(reg, "POST", "/book-catalog/resolve", "resolveBloemBookCatalogResult", "requests", "Resolve a picked result into the identifiers to request it with.", "bearerAuth", 200)
	resolve.Description = bloemBookCatalogRule + " The answer carries the ISBN (ebooks) or ASIN and ISBN (audiobooks) when one is found, and refreshed marks. An ebook's ISBN is an edition of its Open Library work, chosen by the language of the Accept-Language header (its first entry's primary tag), else English, else any language; within those, ebook formats come first, then the newest edition, and audio editions never. A book without an identifier can still be requested: an audiobook without an ASIN, or an ebook whose form the client prefills for a manual ISBN. The first resolve of a result asks the outside sources and counts toward a budget of 60 per minute per account; its answer is kept while the result id is valid (one minute when a source failed), so resolving again, and filing the request, reuse it without asking the sources again. To file the request, send the same result_id as catalog_result_id on the create route."
	bloemRequestDocViewer(reg, &resolve, bloemBookCatalogLane(map[int]string{
		400: "invalid_request: " + bloemRequestBodyRule + ", or result_id is missing or over 128 characters.",
		409: "catalog_result_expired: the result id is unknown or older than its cache entry; search again.",
	}), bloemBookCatalogResolveLimit)
	registerBloemChiDocument[BloemBookCatalogResolveInput, BloemBookCatalogResolveOutput](reg, resolve)

	const coverRule = " The bytes are an image with its Content-Type, served privately for one day (Cache-Control private, max-age=86400). Only covers from the catalog's allowed image hosts are ever fetched."
	imageResponse := func(op *huma.Operation) {
		op.Responses["200"] = &huma.Response{
			Description: "The image bytes.",
			Headers:     map[string]*huma.Header{"Cache-Control": {Schema: &huma.Schema{Type: "string"}, Description: "private, max-age=86400"}},
			Content:     map[string]*huma.MediaType{"image/*": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
		}
	}
	cover := bloemChiDocumentOp(reg, "GET", "/book-catalog/covers/{key}", "getBloemBookCatalogCover", "requests", "Serve a search result's cover.", "bearerAuth", 200)
	cover.Description = bloemBookCatalogRule + coverRule
	bloemRequestDocViewer(reg, &cover, map[int]string{
		404: "not_found: the key is unknown or expired, the catalog is turned off, or the cover could not be fetched.",
		503: "unavailable: cover downloads are busy (with Retry-After) or not configured.",
	}, "")
	imageResponse(&cover)
	registerBloemChiDocument[BloemBookCatalogCoverInput, struct{}](reg, cover)

	for _, lane := range []struct{ path, id, noun, extra string }{
		{"/book-requests/{id}/cover", "getBloemBookRequestCover", "audiobook", ""},
		{"/ebook-requests/{id}/cover", "getBloemEbookRequestCover", "ebook", "request_forbidden: the current organization is not the durable default organization. "},
	} {
		op := bloemChiDocumentOp(reg, "GET", lane.path, lane.id, "requests", "Serve the cover a "+lane.noun+" request kept.", "bearerAuth", 200)
		op.Description = "The cover chosen from catalog search when this profile filed the request. Only the profile that filed it can read it; any other id answers 404." + coverRule
		errs := map[int]string{
			404: bloemRequestNotFound("this profile's "+lane.noun+" request") + " It is also returned when the request kept no cover (has_cover is false) or the cover could not be fetched.",
			503: "unavailable: cover downloads are busy (with Retry-After) or not configured.",
		}
		if lane.extra != "" {
			errs[403] = lane.extra + "Other 403 codes are as for the other " + lane.noun + " request routes."
		}
		bloemRequestDocViewer(reg, &op, errs, "")
		imageResponse(&op)
		registerBloemChiDocument[BloemBookRequestCoverInput, struct{}](reg, op)
	}

	for _, lane := range []struct{ path, id, noun, forbidden string }{
		{"/admin/organization/book-requests/{id}/cover", "getBloemAdminBookRequestCover", "audiobook", ""},
		{"/admin/organization/ebook-requests/{id}/cover", "getBloemAdminEbookRequestCover", "ebook", outsideDefaultAdminCover},
	} {
		op := bloemChiDocumentOp(reg, "GET", lane.path, lane.id, "requests", "Serve the cover of an "+lane.noun+" request in the organization.", bloemOrganizationContextSecurity, 200)
		op.Description = bloemRequestOrgAdminMessage + " Same authority as the request queue; a request of another organization answers 404." + coverRule
		errs := map[int]string{
			404: bloemRequestNotFound("an "+lane.noun+" request") + " It is also returned when the request kept no cover or the cover could not be fetched.",
			503: "unavailable: cover downloads are busy (with Retry-After) or not configured.",
		}
		if lane.forbidden != "" {
			errs[403] = lane.forbidden
		}
		bloemRequestDocErrors(reg, &op, bloemRequestAdminErrors(errs))
		imageResponse(&op)
		registerBloemChiDocument[BloemBookRequestAdminCoverInput, struct{}](reg, op)
	}
}

const outsideDefaultAdminCover = "request_forbidden: the organization is not the durable default organization, or the account or membership no longer qualifies."

// bloemBookCatalogResolveLimit is the 429 of a route that resolves a catalog result.
const bloemBookCatalogResolveLimit = "the account resolved more than 60 new catalog results in a minute; the Retry-After header gives the seconds to wait (rounded up) and the body repeats them as retry_after (rate_limit_exceeded);"
