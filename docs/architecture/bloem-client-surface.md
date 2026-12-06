# How Bloem's native API is organized

`/api/bloem/v2`, Bloem's native API, is a Bloem addition beside Silo's own `/api/v2`. This page explains its layout
in plain language; the technical rules are in the [For developers](#for-developers) section.

Bloem's apps talk to a Bloem server through two APIs: Silo's, for everything Silo has, and
Bloem's own, for what Bloem adds. This page walks through why Bloem has its own API, how it is
laid out, and how an app finds out what a server can do.

## Why Bloem has its own API

A Bloem server must keep working for apps built for Silo, which will never learn a field,
value or route that only Bloem has. So Bloem never changes Silo's routes. It puts everything
of its own under **`/api/bloem/v2`**: Live TV, organizations, plans, campaigns, seasonal packs,
book requests, storage sources, and richer home and title documents for its apps. Silo's
features stay on Silo's own `/api/v2`.

## How it is laid out

![Four bands of routes, grouped by what a caller must show: nothing, an account sign-in with a profile, an account sign-in alone, or an administrator pass](images/client-surface/route-map.svg)

The routes fall into four groups, by what a caller must show:

1. **Public.** Nothing. An app asks these before it signs in: what the server can do, which
   server it is, and the seasonal look of the signed-out pages.
2. **Viewer.** An account sign-in and a chosen **profile**, sent in the `X-Profile-Id` header,
   with the PIN proof when the profile has one. Everything shown is that profile's view: only
   titles it may see, and its own progress.
3. **Account only.** An account sign-in without a profile: the list of the account's
   organizations, and swapping the sign-in for an administrator pass.
4. **Administration.** A short-lived **administrator pass**, for a platform or one
   organization. The storefront's platform routes also take a platform administrator's API
   key. See [how Bloem's security foundation works](bloem-security-foundation.md).

A profile has no sign-in of its own: every route on Bloem's API that is not public needs an
account sign-in or an administrator pass.

## How an app finds out what a server can do

An app asks two public questions before it signs in:

- **"What can this server do?"** `GET /api/bloem/v2/capabilities` lists **feature tokens**,
  short names such as `watch_document_v1`. An app uses a feature only when its token is
  listed, and never guesses from a version number. This answer never fails.
- **"Which server is this, and is it set up yet?"** `GET /api/bloem/v2/server/identity` gives
  the server's ID and name and whether setup is done. This one can say "try again later",
  because it reads the database.

They are separate on purpose: if the first could fail, an app would be back to guessing.

## Progress uploads

An app that was offline uploads its saved positions in one batch to Silo's
`POST /api/v2/sync/progress`.

## Example: a TV app starting up

This example is made up.

1. Anna's TV app asks `GET /api/bloem/v2/server/identity` and finds the server it paired with
   last week, set up and ready.
2. It asks `GET /api/bloem/v2/capabilities` and sees `watch_document_v1`, so it can use
   Bloem's home document.
3. Anna signs in with her email and password, and picks her profile.
4. The app asks `GET /api/bloem/v2/watch/home` with her profile in `X-Profile-Id`. It gets one
   document: the recently added titles her profile may see, her progress on them, and one
   featured film.
5. When an app uploads positions saved while offline, it sends them to Silo's
   `POST /api/v2/sync/progress`.

## Who can change what

| Who | What they manage |
| --- | --- |
| Bloem developers | New Bloem routes go under `/api/bloem/v2` with an OpenAPI declaration and, for a new feature, a feature token. |
| App developers | Reading feature tokens instead of versions, ignoring fields they do not know, and adopting the generated Kotlin and Swift types on purpose ([SDKs and generated contracts](bloem-sdk-compatibility.md)). |

## Words used in the code

| On this page | In the code and repository |
| --- | --- |
| Bloem's API | `/api/bloem/v2`, built by `mountBloem` (`internal/api/router_bloem.go`) and `bloemClientSurface` (`internal/api/router_bloem_client.go`) |
| Viewer group | `RequireAuth`, `optionalLegacyTenant`, rate limiting, `RequireViewerAccess`, `requireBloemLiveTVProfile` |
| What a server can do | `GET /api/bloem/v2/capabilities` (`internal/api/handlers/bloem_system.go`) |
| Which server it is | `GET /api/bloem/v2/server/identity` (`internal/api/handlers/server_identity.go`) |
| Home and title documents | Watch documents, `watch_document_v1` (`internal/watchdoc`) |
| Progress upload | Silo's `POST /api/v2/sync/progress` |

## For developers

- **API:** [apps and clients](../bloem/api/apps.md) (capabilities, identity, Watch,
  persons, collections) and the full
  [API by topic](../bloem/api/README.md). The [wire reference](../bloem-api-reference.md) adds
  behavior that does not fit a schema.

### Namespace rule

`/api/bloem/v2` is the native Bloem API, distinct from upstream Silo's `/api/v2`.
New Bloem-only features belong under `/api/bloem/v2`, because
a deployment must stay usable by upstream Silo clients that will never learn a Bloem-only
field, value or route.

### Routes

| Route | Auth | Notes |
| --- | --- | --- |
| `GET /api/bloem/v2/capabilities` | public | Build capabilities. Never fails. |
| `GET /api/bloem/v2/server/identity` | public | `server_id`, `server_name`, `api_versions`, `bloem_api`, `setup_complete`. `no-store`. |
| `GET /api/bloem/v2/ambience/public` | public | The active deployment-wide seasonal packs, for signed-out pages; always an array. |
| `GET /api/bloem/v2/watch/home` | account + profile | `watch_document_v1` home snapshot. |
| `GET /api/bloem/v2/watch/items/{content_id}` | account + profile | `watch_document_v1` item snapshot. |
| `GET /api/bloem/v2/watch/search` | account + profile | Profile-scoped Watch search. |
| `GET /api/bloem/v2/persons/{person_id}` | account + profile | Profile-scoped person detail and visible filmography. |
| `GET /api/bloem/v2/catalog/items/{content_id}/collections` | account + profile | The visible server collections that contain the item. |
| `GET /api/bloem/v2/opds` | account + profile | Personal OPDS 1.2 acquisition feed for accessible ebooks (Atom `<author>`, OpenSearch pagination counts, `<dc:language>`, signed cover/thumbnail links). Refuses download- or playback-denied profiles with `403 download_forbidden`. |
| `GET`, `HEAD /api/bloem/v2/ebooks/{content_id}/export` | account + profile | Clean-filename attachment download of an accessible ebook file (optional `?file_id=`). Refuses download- or playback-denied profiles with `403 download_forbidden`. |
| `GET /api/bloem/v2/notifications`, `/notifications/sync`, `/notifications/{id}` | account + profile | The profile's inbox, with the alert fields Silo's `/api/v2` projection drops. |

The viewer route group uses `RequireAuth`, `optionalLegacyTenant`/`ResolveLegacy`, rate
limiting, viewer-access resolution and `RequireProfile` (through `requireBloemLiveTVProfile`,
which admits a headerless request only on Live TV's signed delivery paths). They do not
require an explicit tenant-selected account token. Administrative routes use their separate
validated administrative-context authority.

The native namespace also owns operational `/livetv` routes, scoped organization
invitation/audit adapters,
platform campaign/seasonal authoring, the storefront's platform routes (reseller
organizations, accounts, announcements, campaigns, seasonal packs, and organization domains
and branding under `/admin/platform/tenants/{id}/domains` and `.../branding`), the campaign
viewer routes `/promotions` (advertised as `promotions_viewer_v1`), and authenticated
`/ambience` delivery when `seasonal_viewer_v1` is advertised. Seasonal delivery requires a
verified profile in the current active tenant; public branding and `/ambience/public` remain
public-only. Their authorization requirements differ from viewer delivery; see the
[wire reference](../bloem-api-reference.md).

Live TV capability discovery adds optional `xtream_supported` for installed live-provider
support, not permission, encryption readiness or playback success. Server-owned Kotlin/Swift
bindings include this field with absent/false handling. The embedded web uses
`POST /api/bloem/v2/livetv/tuners/xtream` with an authenticated administrator's selected
primary profile and required PIN proof. No Silo `/api/v2` alias or sibling-client provider
administration is supplied. See [Xtream boundaries](xtream-live-tv.md).

The viewer routes use ordinary account sessions and require `X-Profile-Id`.

`feature_tokens` describe additive capabilities, including `watch_document_v1` and
`device_pairing_v1`, and clients must not use a server version for
feature detection. Most tokens are build-level. Retry behavior for mutations is in the
[wire reference](../bloem-api-reference.md#retrying-mutations). A token does not prove that an
unrelated dependency-conditional route is mounted in a particular deployment; clients still
handle the route's response.

### Server identity is its own endpoint

Identity is a sibling of the capability document rather than a section inside it. The
capability document must never fail: a probe that can itself be unavailable leaves a client
interpreting exactly the ambiguous state the probe exists to replace. Its one
runtime-dependent token, `native_audiobook_presentations_v1`, is omitted while the
native-audio readiness check is false; the other conditional tokens follow what was wired at
startup. The response stays `200`. Identity resolves the `server.instance_id` setting through the database and
legitimately answers `503`, and its `setup_complete` flips exactly once, so it is served
`no-store`. Folding the two together would either make the capability probe fallible or leave
the identity fields silently absent.

Silo's health probe answers `server_name` and `server_id` from the Jellyfin compatibility
configuration, as upstream does. Health fields are not a scope key; the native identity
endpoint is authoritative for that purpose. See
[protocol compatibility](bloem-protocol-compatibility.md).

### OPDS 1.2 feed and ebook export

`BloemOPDSHandler` (`internal/api/handlers/bloem_opds.go`, mounted on the
viewer group in `internal/api/router_bloem_client.go`, OpenAPI declared in
`internal/apiv2/bloem_native_opds.go`) serves two ebook acquisition routes:

- `GET /api/bloem/v2/opds` returns an Atom/OPDS 1.2 acquisition feed
  (`application/atom+xml;profile=opds-catalog;kind=acquisition;charset=utf-8`,
  `Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff`)
  filtered by the profile's organization, allowed libraries and maturity limits.
  Query parameters are `q` (search term), `limit` (default 50, max 100) and
  `offset`. The feed includes `<author><name>Bloem</name></author>`,
  OpenSearch counts (`opensearch:totalResults`, `opensearch:itemsPerPage`,
  `opensearch:startIndex`), pagination links, `<dc:language>`, `<dc:issued>`,
  EPUB-first acquisition links pointing at `/api/bloem/v2/ebooks/{content_id}/export`,
  and resolved signed cover/thumbnail links (`http://opds-spec.org/image` and
  `http://opds-spec.org/image/thumbnail`).
- `GET` and `HEAD /api/bloem/v2/ebooks/{content_id}/export` stream an
  accessible local or native-storage ebook file (selected by optional positive
  integer `?file_id=`, defaulting to the preferred readable file) with
  `Content-Disposition: attachment` and a sanitized title-based filename (up to
  120 runes plus format extension).
- Both endpoints enforce `BloemContentAccessFilter` and return
  `403 download_forbidden` when `DownloadDenied` or `PlaybackDenied` is set.

On the real-time event stream (`evt.ChannelUserState`), book request state
transitions also emit secret-free `book_request.updated` events scoped to the
requester's `UserID` and `ProfileID` (`internal/bookrequests/events.go`,
`internal/api/bloem_book_requests.go`).

### Progress sync

Clients upload offline progress to Silo's `POST /api/v2/sync/progress`, which reports
`success` or `failure` per item. Bloem has no progress-sync route or token of its own.

### Response and dependency behavior

The native surface may add fields and routes without preserving an upstream Silo wire shape.
Clients must ignore response fields they do not understand. The public identity route is
always mounted. Other handlers are conditionally assembled; a handler absent from the router
yields `404`. Watch is mounted when its reader dependencies exist. Its catalog reader is also
always passed to the Watch handler as the searcher, so a deployment without the optional
search provider returns a valid `200` search document with no items rather than `503` when
Watch itself is mounted.

### Wiring

`mountBloem` builds the native surface from `Dependencies` inside
`internal/api/router_bloem.go` and `internal/api/router_bloem_client.go`, rather than
receiving handlers assembled by Silo's router. That independence is the point: a native route
can be added, changed or removed without editing `internal/api/router.go` at all.

The embedded web keeps working Silo v2 screens and adds native adapters at the owning feature
boundary. See [web coverage](bloem-web-feature-coverage.md) for route ownership,
validation and remaining acceptance. Current server-owned Kotlin/Swift bindings are generated artifacts; their presence
is not evidence that sibling client implementations have shipped these workflows. The
[SDK compatibility guide](bloem-sdk-compatibility.md) describes the source revision, digest
checks and explicit consumer adoption procedure.

Technical pages:

- [How Bloem's security foundation works](bloem-security-foundation.md): sign-ins,
  administrator passes and tenant checks.
- [Live TV client access](live-tv-client-access.md).
- [How apps connect](bloem-apps.md).
- [Server identity](server-identity.md).

The pictures are SVG files under `images/client-surface/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
