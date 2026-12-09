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
| Matching every five minutes | the `bloem_reconcile_book_requests` task |

## For developers

- **API:** [requests](../bloem/api/requests.md): filing and reading book
  requests, organization queues and acquisition connections. Movie and series
  requests are Silo's `/api/v2`; see Silo's [media requests](media-requests.md).
- Capabilities: `audiobook_requests_v1`, `ebook_requests_v1` and
  `book_request_connection_admin_v1`, each
  advertised only when its routes are mounted.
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
