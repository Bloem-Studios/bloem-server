# How ebook requests work

The ebook request lane is a Bloem addition: Silo's request service covers movies and series through TMDB, and
Bloem's book lanes sit beside it. The technical rules are in the [For developers](#for-developers) section.

A viewer in the default organization can ask for an ebook by its ISBN, and Bloem
can have Bookwarehouse supply it. This page walks through who can ask, how a
request becomes a book in the library, what Bloem does when it is not sure a
request reached Bookwarehouse, and who manages the lane. The overview of all
three request kinds is [how requests work](bloem-requests.md).

## Who can ask

- **The lane is off until a platform administrator switches it on.** While it is
  off, nobody can file or approve, but people can still see their history and
  withdraw, and administrators can still decline.
- **Only the default organization.** Bloem's own direct customers can ask. A
  reseller organization's people cannot, not even its administrators.
- **Only by ISBN.** The **ISBN** is the number that identifies an edition. A
  ten-digit ISBN is turned into the thirteen-digit form. A title, an author or an
  ASIN alone is not accepted.
- **The plan must allow requests.** Ebooks follow the same request settings as
  other requests, but are counted on their own, apart from audiobooks, movies and
  series. Withdrawing still counts; a decline gives the count back.
- **One request per tap.** An app sends an **idempotency key** with each new
  request, so a retry after a lost answer returns the first request.

The web app offers ebook requests. Bloem's phone and TV apps don't yet, and
Jellyfin and Audiobookshelf apps never see this lane.

## From request to book

![Six steps from a viewer asking by ISBN to an EPUB or PDF in the linked library, with what must match at the end](images/ebook-request-foundation/journey.svg)

1. **Ask.** A profile in the default organization gives an ISBN.
2. **Approve.** Automatically, when the request settings say so, or by an
   administrator of the default organization.
3. **Hand over.** Bloem sends it to **Bookwarehouse** through a **connection**: a
   saved Bookwarehouse address and key, linked to one Bookwarehouse ebook
   library. With no usable connection, the approved request simply waits.
4. **Prepare.** Bookwarehouse works on the order. Bloem asks how it is going
   every five minutes.
5. **Wait for the library.** When Bookwarehouse says it is done, the request waits
   for the library scan.
6. **Done.** The request is fulfilled when an EPUB or PDF with that ISBN appears
   in the linked library. The requester gets a notice, can open the book or
   download a clean-filename copy directly from their requests list, and can
   browse their accessible ebooks in a compatible reader app through their
   personal **OPDS 1.2** feed (`/api/bloem/v2/opds`).

A similar title, an audiobook with the same ISBN, or a book in another library
never completes the request. There is no "mark fulfilled by hand" for ebooks.

Both the viewer and administrator ebook queues refresh automatically every
15 seconds while requests are in flight, alongside live `book_request.updated`
updates. Administrators can use **Approve all pending** and **Retry all
failed** on the queue page to act on every matching request on the current page
in sequence.

## When Bloem is not sure

![Two cases after a failed hand-over: when Bloem is not sure, it only asks Bookwarehouse; when it knows nothing was sent, it sends again](images/ebook-request-foundation/not-sure.svg)

Bookwarehouse cannot tell a repeated order from a new one. So if Bloem doesn't
know whether its order arrived (a timeout, or Bloem restarted at the wrong
moment), it never sends the order again. It only asks Bookwarehouse what
happened. The requester sees:

> Submission outcome is unknown; checking the backend without submitting again.

When Bloem knows for certain that nothing was sent, for example because
Bookwarehouse refused the order before taking it or the plugin was not running,
it sends again later:

> The submission did not reach the backend; it will be submitted again.

After five failures the request stops as **failed**. An administrator's retry
then sends again if nothing was ever sent, or checks the existing order if
something might have been. If a retired connection is replaced by an active
one, stranded failed requests targeting the retired connection can be
reassigned onto the active connection without carrying over the old failure
count.

Withdrawing a request, or switching the lane off, only affects Bloem.
Bookwarehouse may finish work it already started.

## Search before asking

A viewer who can ask finds the book by searching its title or author instead of
typing an ISBN. Search asks Apple Books (forgiving of misspellings) and Open
Library at the same time, shows covers, authors and years, and marks books that
are **In library**, **Requested here** or **Requested by you**. With an empty
search box the page shows Apple's ebook chart, Open Library's trending list and
**Popular here**. Results show no ISBN: one book has many editions and
translations, and the search lists mix them. Picking a result opens a sheet with
the ISBN Bloem will send, the one it picks from the book's editions in Open
Library:

1. Editions in the viewer's language (the browser's preferred language), else
   in English, else in any language.
2. Among those, an ebook edition first: one whose format mentions ebook, EPUB,
   Kindle or electronic. Then the newest.
3. Audio editions are never picked.

When no ISBN turns up, the sheet says so and opens the manual form with the
title and author filled in. The manual form is always there under **Can't find
it? Enter the details yourself**.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Switching the lane on and off, Bookwarehouse connections, linking a connection to a library, and testing a connection. They work as the default organization or in the Platform context. |
| Administrator of the default organization | The ebook queue: approve, decline, retry. |
| A profile in the default organization | Asking, following and withdrawing its own requests. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Ebook request | a `bloem_book_requests` row with `media_type` `book` (`internal/bookrequests`) |
| Switching the lane on | the server setting `bloem.requests.ebooks_enabled`, exactly `true` |
| Bookwarehouse | the `bloem.requests.bookwarehouse` plugin, or the `ebooks` capability of `bloem.storage.bookwarehouse`, both through `request_router.v1` |
| Connection | a `request_integrations` row that advertises `book`, or a `bloem_storage_request_integrations` row (`capability_id = 'ebooks'`) |
| Linked library | a native Bookwarehouse ebook library (storage plugin `bloem.storage.bookwarehouse`), bound in `bloem_ebook_request_integrations` (or `bloem_storage_request_integrations.media_folder_id`, constrained to that connection's storage source) |
| Hand over | a dispatch in `bloem_ebook_request_dispatches` |
| Checking every five minutes | the hidden `bloem_reconcile_book_requests` task |
| Waiting for the library | fulfilment `awaiting_library` |
| Live status event | `book_request.updated` on `user_state` (`internal/bookrequests/events.go`) |
| Personal OPDS feed | `GET /api/bloem/v2/opds` (`internal/api/handlers/bloem_opds.go`) |
| Ebook copy export | `GET` and `HEAD /api/bloem/v2/ebooks/{content_id}/export` |

## For developers

- **API:** [requests](../bloem/api/requests.md): the viewer routes under
  `/api/bloem/v2/ebook-requests`, the queue under
  `/api/bloem/v2/admin/organization/ebook-requests`, the policy switch
  `PUT /api/bloem/v2/admin/organization/ebook-request-policy`, and the
  connection routes under
  `/api/bloem/v2/admin/organization/ebook-request-integrations`.

### Lane boundary

Ebook requests use `internal/bookrequests` and the Bloem-owned
`bloem_book_requests` table with media type `book`. The existing Requests page
and organization admin queue select this lane with `kind=ebook`. Audiobooks
keep their own routes, quota counters, retry semantics and manual completion
([how audiobook requests work](bloem-audiobook-requests.md)); Silo's TMDB
request table stays separate.

### Search and top books

`internal/bookcatalog` serves the ebook page (`kind=ebook`); the shared rules
(4-second source budget, merging, caches, the 30-searches-a-minute limit, the
`bloem.book_catalog.enabled` and `bloem.book_catalog.country` settings that fail
closed, covers and their host allowlist, marks, Popular here, and the
`book_catalog_search_v1` token) are in
[how requests work](bloem-requests.md#for-developers). What is specific to
ebooks:

- The catalog routes give a viewer who can't file ebook requests the same `403`
  the ebook create route gives (`request_forbidden` or `requests_disabled`), so
  search follows the lane's default-organization rule and switch. Only a missing
  ebook lane answers `404 not_found`.
- Ebook search asks Apple Books and Open Library. An ebook result carries no
  `isbn`: Open Library's search-level `isbn` list mixes every edition and
  translation of a work, so the service keeps it for marks only. Resolving a
  result always picks the ISBN-13 from the Open Library work's editions
  (`works/<id>/editions.json`, `OpenLibrary.ChooseISBN`) in the order above.
  The viewer's language is the primary tag of the first `Accept-Language` entry
  (`bookcatalog.ViewerLanguage`), mapped to Open Library's language codes
  (`/languages/ger`); a language without a code counts as English. Only a book
  with no work key keeps an ISBN its source gave, or else finds the work by
  title and first author. A source failure while resolving leaves the ISBN
  empty rather than failing, which opens the prefilled manual form. The kept
  resolution is per result and edition language.
- `catalog_result_id` on `POST /ebook-requests` replaces the client's title,
  authors and ISBN with the resolved record; with it, the body's `isbn` is
  optional. The ISBN is still normalized and checked as before, and every other
  admission rule (switch, organization, limits, duplicates) is unchanged.
- In library marks look only at the linked ebook libraries the profile can open.
  The mark matches by any ISBN the search found for the book (ebook identifiers
  are ISBN-only; an ASIN-only book falls back to title and author).
- Popular here counts ebook requests (`media_type` `book`) and ebook reader
  progress in the organization's libraries.

### Admission and authority

Filing and approval require the exact unencrypted value `true` for
`bloem.requests.ebooks_enabled`; the default is `false`. Global request policy
must also permit the operation. The caller needs an enabled account and active
membership in the durable default organization (`organizations.is_default`).
Ordinary viewers need a verified current profile belonging to that account and
organization. Hosted (reseller) organizations cannot file, including their
administrators.

Authorized history, denial and local cancellation remain available after
opt-out. Mutations require the current request revision. Withdrawal keeps quota
usage; denial refunds it. Quotas inherit existing request/group policy but count
ebooks independently from audiobooks and movie/series requests.

ISBN is mandatory. Valid ISBN-10 converts to canonical ISBN-13; ASIN and
title-only identities are unavailable. Filing uses a durable `Idempotency-Key`
scoped to organization, account and profile. Identical normalized retries
return the retained request; changed payloads or cross-kind key reuse conflict.
Existing audiobook digests remain valid.

### Fulfillment boundary

Acquisition uses either the standalone ordinary plugin
`bloem.requests.bookwarehouse` or the `ebooks` capability of a native
`bloem.storage.bookwarehouse` storage installation, both through the SDK
`request_router.v1` interface. Ordinary connections reuse Silo's encrypted
`request_integrations` store and must explicitly advertise `book`; an empty
media-type list does not qualify. Storage-backed connections live in Bloem's
`bloem_storage_request_integrations` table, carry no credentials of their own
(the native plugin reads its Bookwarehouse URL and API key from
`bloem_storage_installation_configs`), and bind only to an ebook library backed
by that same storage source. Integration IDs are opaque strings.

Platform administrators configure the lane from an administrative context for
the default organization or a verified platform context. Platform setup resolves
only the default organization and checks its active account and membership; an
initializing default is allowed only while Silo switching is enabled (the
`public.bloem_silo_switching` flag; see
[Silo backend switching](silo-backend-switching.md)). This exception applies only
to ebook setup (`ResolvePlatformViewer` in
`internal/api/bloem_ebook_request_setup.go`), not to organization session
selection or request queues. Policy, connection creation and library binding are
separate mutations. Connections default to EPUB and HTTPS; trusted local HTTP
requires explicit opt-in. PDF requires an explicit connection configuration
opt-in. Responses never contain connection credentials.

`POST .../ebook-request-integrations/{id}/test` runs the plugin's
`TestConnection` against a saved connection the lane can use, for a platform
administrator. It returns `{ok, message}` with HTTP 200 whether or not the test
passed. Transport errors become fixed text, and a plugin message that repeats
the saved API key is withheld. A test is a provider read; it does not touch
dispatch state.

Each connection must be linked to an enabled native Bookwarehouse ebook library
accessible to the default organization. Approved requests remain awaiting
fulfillment when no eligible bound connection exists. Dispatch freezes a
secret-free descriptor containing the connection, installation, configuration,
binding and storage-source revision. Changes invalidate its use rather than
silently redirecting existing provider work to another library or account.

### Recovery and concurrency

The hidden book reconciliation task (`bloem_reconcile_book_requests`) runs every
five minutes with bounded batches. PostgreSQL leases permit multiple server
replicas. Provider RPCs run outside database transactions, after persisting a
dispatch-start marker. Policy epochs fence responses across transient
disable/enable changes; narrow observers accept ordinary upstream settings
writes while advancing only Bloem-owned state.

Bookwarehouse lacks atomic idempotency. After an uncertain submission or process
loss, recovery and status calls only read provider state. They never blindly
repeat the acquisition POST. Retained receipts bind the canonical ISBN, format
and original submission identity. Canceling and refiling the same ISBN keeps
that submission identity and recovers previous work before any new submission.
Unresolved state remains visible for admin review and retry. A host failure
before RPC entry, or the plugin's `FailedPrecondition`/`InvalidArgument` rejection
before submission, proves that nothing was sent and clears only a new,
receipt-free started claim. Generic transport errors remain uncertain and
recover only through reads. The library loader carries the storage location's
selection revision into its authority check.

The requester-visible reason follows that distinction. An uncertain outcome
reads "Submission outcome is unknown; checking the backend without submitting
again." A proven non-submission reads "The submission did not reach the
backend; it will be submitted again." That covers a plugin refusal and a host
failure before the call, such as an unavailable plugin or a failed
revalidation. Uncertain checks back off from 30 seconds, doubling up to 15
minutes. After five failures the request is `failed`: a non-submission says that
an administrator retry submits again ("Submission failed repeatedly before
reaching the backend; retry submits it again."), and an uncertain one says that
retry checks the existing submission ("Backend checks stopped after repeated
failures; retry checks the existing submission."). A provider-reported failure
is `failed` at once ("The backend could not fulfill this request; retry checks
the existing submission.").

Cancellation affects Bloem only. Bookwarehouse may continue work already
started. Disabling acquisition blocks new provider work; it does not promise
provider cancellation. Provider errors exposed to clients exclude credentials
and raw backend responses.

When a retired integration leaves failed or retry-exhausted dispatches behind,
`Service.ReassignStrandedFailed` (`internal/bookrequests/reconcile_stranded.go`,
using `IsStrandedDispatch`) deletes the retired dispatch rows for approved
active requests whose `integration_id` is absent from the active integration
set, resets `fulfilment` to `awaiting_fulfilment`, increments `revision` and
triggers an immediate reconciliation pass onto the live integration.

State transitions emit secret-free `book_request.updated` events on
`evt.ChannelUserState` scoped to `UserID` and `ProfileID`
(`internal/bookrequests/events.go`, `publishBookRequestEvent` in
`internal/api/bloem_book_requests.go`). Both `BloemRequests.tsx` and
`BloemAdminRequests.tsx` run a 15-second `refetchInterval` whenever loaded
requests are in flight, and `BloemAdminRequests.tsx` provides bulk **Approve
all pending** and **Retry all failed** buttons on the current page when more
than one matching request is present.

### Completion and notifications

Provider completion means awaiting a library scan. Fulfillment requires an
ISBN-matching `media_items.type=ebook` item with an `ebook` ISBN provider ID
in the retained linked library, a `probe_source=storage` EPUB/PDF file
reference, canonical catalog location and the retained storage-source identity.
A filesystem replacement, missing file, foreign library, audiobook or title
match cannot complete the request. Manual ebook fulfillment is unavailable.
The ISBN is compared without hyphens or spaces, in upper case, through the
partial expression index `bloem_ebook_isbn_idx` on `media_item_provider_ids`
(ebook ISBN rows only). `findEbookLibraryMatch` looks the ISBN up first and
joins only the matching ebooks; without the index each dispatch check read every
ebook's identifiers (about 8 s per check on production in November 2026).
Catalog completion does not claim provider liveness or a successful reader open.

Submitted notices go to current organization administrators; approval, decline
and completion go to the current requester. Kind-aware lifecycle notices link
to the ebook lane. Library-completion delivery checks current catalog access
and retries durably. No tenant book titles go to deployment-wide broadcasts.

### Personal OPDS feed and ebook export

Bloem's native client surface exposes two viewer-authenticated endpoints
(`internal/api/handlers/bloem_opds.go`, mounted in
`internal/api/router_bloem_client.go`, OpenAPI declared in
`internal/apiv2/bloem_native_opds.go`) for reading and exporting accessible
ebooks outside the web reader:

- `GET /api/bloem/v2/opds` returns an OPDS 1.2 acquisition feed
  (`application/atom+xml;profile=opds-catalog;kind=acquisition;charset=utf-8`,
  `Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff`) scoped
  to the viewer's organization, profile libraries and maturity limits. It
  supports `?q=`, `?limit=` (default 50, max 100) and `?offset=`, and includes
  the Atom feed `<author>` (`Bloem`), OpenSearch pagination counts
  (`opensearch:totalResults`, `opensearch:itemsPerPage`,
  `opensearch:startIndex`), `self`/`start`/`sort/new`/`previous`/`next` links,
  `<dc:language>`, `<dc:issued>`, genre categories, acquisition links (EPUB
  files ordered first) and resolved cover/thumbnail links
  (`http://opds-spec.org/image` and `http://opds-spec.org/image/thumbnail`).
- `GET` and `HEAD /api/bloem/v2/ebooks/{content_id}/export` (optional positive
  integer `?file_id=`) stream the authorized local or native-storage ebook file
  with `Content-Disposition: attachment` and a sanitized title-based filename
  (up to 120 runes plus format extension).
- Both routes enforce the profile's content access filter and refuse profiles
  whose plan denies playback or downloads with `403 download_forbidden`.
- On the web **Ebooks** request tab (`web/src/bloem/BloemRequests.tsx`),
  viewers can copy their personal `/api/bloem/v2/opds` feed URL and trigger a
  clean-filename download on fulfilled ebook requests.

### Client scope

`ebook_requests_v1` advertises the mounted API, while its per-profile capability
reports opt-in and current policy. This increment supports embedded web/admin
flows. Ebook request adoption in Bloem Apple and Android is deferred. Ebook
requests are open to any user of Bloem: the five viewer routes (capability,
history, filing, read and withdrawal) take an account session and the selected
profile, and approval, retry and setup stay administrative. Jellyfin and
Audiobookshelf do not expose this Bloem request API. Automatic
audiobook acquisition uses its own lane.

Technical pages:

- [How requests work](bloem-requests.md): the three request kinds side by side.
- [How audiobook requests work](bloem-audiobook-requests.md): the other book lane,
  which shares the queue table and the five-minute task.
- [Native storage](bloem-native-storage.md): Bookwarehouse storage sources and
  the libraries they feed.
- [Silo backend switching](silo-backend-switching.md).

The pictures are SVG files under `images/ebook-request-foundation/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
