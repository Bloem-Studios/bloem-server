# How requests work

Movie and series requests are Silo's request service; Bloem adds organization and
profile checks to it, and two request lanes of its own, for audiobooks and ebooks.
The technical pages and the API are in the [For developers](#for-developers)
section.

A **request** is a viewer asking for something the library doesn't have yet.
Bloem has three kinds, each with its own queue and its own count. This page
compares them, follows one audiobook request from start to finish, and says who
manages what.

## Three kinds of request

![Movies and series, audiobooks and ebooks: who can ask, what they give, where it comes from, when it is done](images/requests/three-kinds.svg)

- **Movies and series** use Silo's request service. A viewer finds a title on
  TMDB, chooses seasons for a series, and routing rules send it to a connected
  service such as Radarr or Sonarr. Bloem adds one thing: the request is checked
  against the viewer's organization and profile, not just the account
  ([how request rules apply](bloem-request-policy.md)). Whether a title is
  already available counts only the organization's own libraries and the
  platform libraries it is entitled to: the viewer's organization for detail,
  search, seasons, the watchlist and a new request, and the organization a
  request was filed in when the reconcile pass completes it from the library
  (`internal/requests/bloem_presence_scope.go`). Another organization's
  library never makes a title available.
- **Audiobooks** are Bloem's own lane. A viewer gives an ISBN or ASIN, or a title
  and author. If an audiobook service is connected, it fetches the book;
  otherwise an administrator adds it. The request is done when a book with the
  same ISBN or ASIN appears in the organization's catalog
  ([how audiobook requests work](bloem-audiobook-requests.md)).
- **Ebooks** are Bloem's own lane too, and off until a platform administrator
  switches them on. Only profiles in the default organization can ask, and only
  by ISBN. Bookwarehouse supplies the book into a linked library, and the request
  is done when an EPUB or PDF with that ISBN appears there
  ([how ebook requests work](bloem-ebook-request-foundation.md)).

Each kind counts separately against the request limits, which come from the
account's own settings, its group and the server's defaults, in that order.
Requests from all of an account's profiles share one count.

The web app offers all three. Bloem's phone and TV apps offer movie and series
requests; they have not added audiobook or ebook requests yet.

## An audiobook request, start to finish

![Five steps: ask, approve, fetch, scan and match, done](images/requests/journey.svg)

1. **Ask.** A profile asks for a book. It counts against the account's limit.
2. **Approve.** Automatically, or by an administrator of the organization. A
   decline gives the count back; withdrawing a request does not.
3. **Fetch.** A connected audiobook service downloads it. Without one, an
   administrator adds the book by hand.
4. **Scan and match.** Every five minutes Bloem looks for a book with the same
   ISBN or ASIN in the catalog. A similar title is never enough.
5. **Done.** The requester gets a notice, and the book is in the library.

Good to know:

- Profiles on one account don't see each other's requests. Organization
  administrators see their own organization's queue, never another's.
- Asking twice for the same book in one organization is refused as a duplicate,
  without showing who asked first.
- An administrator can mark an audiobook request fulfilled by hand. That records
  the decision; it doesn't claim the book is playable. Ebook requests have no
  such shortcut.
- Apps send an `Idempotency-Key` with each new audiobook or ebook request, so a
  retry after a lost answer returns the first request instead of filing a second.
- Book titles never go into announcements for the whole server; notices go only
  to the requester and the organization's administrators.
- Book request state changes emit live `book_request.updated` updates, and
  viewer and organization queues auto-refresh every 15 seconds while requests
  are in flight. Administrators can approve all pending requests (or, for
  ebooks, retry all failed requests) on the current page in one action.
- Fulfilled ebooks can be downloaded directly with a clean title filename from
  the **Ebooks** tab or browsed in compatible reader apps via the personal
  OPDS 1.2 feed (`/api/bloem/v2/opds`).

## Searching before asking

On the audiobook and ebook pages, a viewer searches by title or author and picks
the real book instead of typing its details. A misspelled name still finds the
book. Each result shows a cover, the title, the authors and the year, and for
audiobooks the narrators and length. Picking a result fills the request with a
real ISBN (ebooks) or ASIN (audiobooks), so nobody types an identifier. When the
search box is empty, the page shows top books to browse. The manual form stays
behind **Can't find it? Enter the details yourself**.

- **Marks.** A result says **In library** (with a link to open it, only for
  books the viewer's profile can open and that have a file on disk), **Requested
  here** (someone in the organization has an open request with one of its
  identifiers, or with the same title and author), or **Requested by you**.
  Requested here never says who asked.
- **Top books.** Apple's bestseller chart and Open Library's trending list, plus
  **Popular here**: books many people in the viewer's own organization asked for
  or read. A book shows in Popular here only when at least three different
  accounts asked for it in the last 90 days, or opened it in the last 30, so one
  person's taste never shows. Requests an administrator declined or the viewer
  withdrew don't count. A title that is only a request, not yet in the library,
  is hidden from profiles with an age limit.
- **Outside services.** Bloem's server asks Apple Books, Audible and Open
  Library, never the viewer's browser, and sends them nothing about the viewer.
  A service that is down or slow is skipped; the others still answer. A platform
  administrator can turn the catalog off, and then the page shows the manual form
  only.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Request routing and integrations for movies and series (server-wide). The audiobook service connection and its library, set up from an organization's administrative context. The ebook lane and its Bookwarehouse connection. |
| Organization administrator | Their organization's audiobook queue, and the ebook queue in the default organization only: approve, decline, retry, and for audiobooks mark fulfilled. Request limits on their own organization's groups. |
| Viewer | Asking, following and withdrawing their own requests. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Movie and series requests | Silo's `internal/requests`, with Bloem's adapters in `internal/requests/bloem_*.go` |
| Audiobook and ebook requests | `internal/bookrequests`, table `bloem_book_requests` (`media_type` `audiobook` or `book`); the web app picks a lane with `kind=audiobook` or `kind=ebook` |
| Audiobook service | the `bloem.requests.audiobooks` acquisition backend |
| Bookwarehouse lane | the `bloem.requests.bookwarehouse` plugin; switched on by `bloem.requests.ebooks_enabled` |
| Book search and top books | `internal/bookcatalog`; routes under `/api/bloem/v2/book-catalog` |
| Matching every five minutes | the `bloem_reconcile_book_requests` task |

## For developers

- **API:** [requests](../bloem/api/requests.md): filing and reading book
  requests, organization queues and acquisition connections. Movie and series
  requests are Silo's `/api/v2`; see Silo's [media requests](media-requests.md).
- Capabilities: `audiobook_requests_v1`, `ebook_requests_v1` and
  `book_request_connection_admin_v1`, each
  advertised only when its routes are mounted, plus `book_catalog_search_v1`,
  advertised only while the catalog is on.
- **Book catalog** (`internal/bookcatalog`, handlers in
  `internal/api/handlers/bloem_book_catalog.go`, OpenAPI in
  `internal/apiv2/bloem_book_catalog_document.go`). The ebook and audiobook
  pages share it; each page's detail is in
  [ebook requests](bloem-ebook-request-foundation.md#search-and-top-books) and
  [audiobook requests](bloem-audiobook-requests.md#search-and-top-books). The
  rules that hold for both lanes:
  - *Sources.* Search asks two sources at once (ebooks: Apple Books and Open
    Library; audiobooks: Audible and Apple), for up to 100 results from Apple
    and 50 from the others. Each source has a 4-second budget; a failing source
    is skipped and logged and never fails the search, and a list missing its
    results is cached for a minute only. A chart or trending source that fails
    is not asked again for a minute. Merging takes the sources' results in
    turns by rank, drops duplicates by normalized title (a trailing
    "(Unabridged)" ignored) and first author (Apple's "A, B & C" split into
    authors), and keeps the richest copy, up to 120 results. Ranking then
    scores each book on four things added up: how well the title and authors
    match the query (the title is the query, every
    word found, some, none), how high a source ranked it, how many sources
    listed it, and how popular it is at its source (Apple and Audible rating
    counts, Open Library reading logs, on a log scale). A source that lists
    one book several times counts once. A book missing query words gets
    popularity credit only when a source ranked it in its top 10: sources find
    series books by series name ("wheel of time" finds "The Eye of the
    World"), but a famous book far down a list should not climb on fame
    alone. A word matches exactly, as the start of a word when it is the
    query's last, or with one typo (two in words of eight letters or more).
    Search answers 20 results a page (`page` 1 to 6, `has_more`), all from the
    one cached list; the web page's Show more button loads the next page. A
    query under 3 characters returns no results and calls no source.
  - *Cache and rate limits.* Search results are cached for 10 minutes per kind,
    query and country, charts and trending for 6 hours, Popular here for 15
    minutes per user, profile and policy revision. The cache is Redis when
    present and in-process otherwise. Each account may search 30 times a minute;
    beyond that the route answers `429` with `Retry-After`. Cache hits and
    later pages count; only queries under 3 characters skip the count.
    Resolving has its own budget of 60 a minute per account, counted only when a resolve asks the
    sources (see below), with the same `429`.
  - *Settings.* `bloem.book_catalog.enabled` (default on) and
    `bloem.book_catalog.country` (default `us`; picks Apple's storefront, the
    Audible marketplace and the chart country). Off, the routes answer `404`
    and the token is not advertised. A database error while reading the
    settings fails closed: the catalog counts as off until the read works. A
    missing row means on.
  - *Result ids and resolve.* A result carries an opaque `result_id`, valid as long as
    the list it came from stays cached (10 minutes for search, 15 minutes for
    Popular here). Charts and trending hold public data only, so their cached
    list keeps its ids and every viewer shares them for 6 hours; each id lives
    30 minutes past its list. Search and Popular here mint ids per response.
    `POST /book-catalog/resolve` returns the ISBN or ASIN to request with. The
    first resolve of a result asks the sources and keeps the answer beside the
    result record (`resolved:<id>:<language>`) for the rest of the record's life;
    a resolve that a source failure cut short is kept for one minute only. A
    source failure degrades to no identifier (the ebook page opens the manual
    form prefilled; an audiobook is still requestable by title and author). The
    create routes accept `catalog_result_id`; the server then fills title,
    authors, identifiers and cover from its own record, reusing the kept
    resolution, so the request carries what the sheet showed without a second
    outside call, and a client cannot pair one book's name with another's ISBN.
    Title and authors from a source are cut to the 500-byte field limit. An
    expired id answers `409 catalog_result_expired`.
  - *Covers.* A result's `cover_url` is a Bloem route
    (`GET /book-catalog/covers/{key}`), never an outside address. The key maps to
    an outside URL the server itself found, and it is fetched only when its host
    is on one allowlist (`bookcatalog.AllowedCoverURL`): https on
    `*.mzstatic.com`, `covers.openlibrary.org` or `m.media-amazon.com`. An unknown
    or expired key is a 404, and the client never supplies a URL, so the route is
    not an open proxy. The catalog's HTTP client also refuses a redirect to
    another host or to http. Covers are fetched by their own image fetcher
    (`imagecache.NewRemoteFetcher`), not Silo's poster fetcher. A request made
    from a result stores `catalog_cover_url` and `catalog_source` on
    `bloem_book_requests`; the viewer's and the administrator's queues show it
    through `.../book-requests/{id}/cover` and `.../ebook-requests/{id}/cover`
    (and the organization's `.../cover` routes), with the same allowlist and
    organization check.
  - *Marks.* In library needs an accessible catalog item in the lane's libraries
    with a live file (`missing_since IS NULL`) matching by ISBN or ASIN, or by
    normalized title and author when the book has no identifier. Requested here
    and Requested by you read open requests in the viewer's organization and
    match on a shared ISBN or ASIN or on normalized title and first author, for
    every request, with or without identifiers; the wire value is a boolean and
    carries no requester.
  - *Popular here.* Thresholds and windows as above (`popularMinAccounts` 3, 90
    and 30 days), per organization and per viewer scope, never across
    organizations. Audiobook listening reads `user_watch_progress` through the
    Bloem index `bloem_user_watch_progress_item_idx` on
    `(media_item_id, updated_at)`, built `CONCURRENTLY` after dropping an
    invalid copy an interrupted build left; time it on production data before a
    deploy. `updated_at` is already indexed on that table, so the index adds no
    new cost to progress writes. A Popular here read error is logged and leaves
    the section out.
- Live book request state transitions (`internal/bookrequests/events.go`,
  published on `evt.ChannelUserState` as `book_request.updated` in
  `internal/api/bloem_book_requests.go`), smart 15-second auto-refresh on
  active queues, and bulk **Approve all pending** / **Retry all failed**
  actions (`web/src/bloem/BloemAdminRequests.tsx`).
- First-pass subtitle-stripped audiobook retry
  (`internal/bookrequests/audiobook_dispatch.go`) and stranded failed dispatch
  reassignment onto active integrations
  (`internal/bookrequests/reconcile_stranded.go`).
- Personal OPDS 1.2 feed (`GET /api/bloem/v2/opds`) and clean-filename ebook
  export (`GET`/`HEAD /api/bloem/v2/ebooks/{content_id}/export`,
  `internal/api/handlers/bloem_opds.go`).
- [How request rules apply](bloem-request-policy.md): profile-verified quotas and
  organization scope on Silo's request service.
- [How audiobook requests work](bloem-audiobook-requests.md) and
  [how ebook requests work](bloem-ebook-request-foundation.md).

The pictures are SVG files under `images/requests/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
