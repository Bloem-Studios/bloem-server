# How apps connect

Silo's API and its Jellyfin and Audiobookshelf servers run in Bloem as Silo ships them. Bloem adds its own API,
`/api/bloem/v2`, for its own apps, scopes every entrance to an organization, and adds organization domains
and remote control. This page explains it in plain language; the technical rules are in the
[For developers](#for-developers) section and the pages it links.

## Which apps connect, and where

![One Bloem server with three entrances and the apps that use each](images/apps/doors.svg)

A Bloem server has three entrances:

- **The main address** serves the web app, Bloem's Android and Apple apps, and
  Silo's own apps. It speaks Silo's API (`/api/v2`) plus Bloem's own extras under
  `/api/bloem/v2`. In Bloem's Docker setup it is port 8090.
- **The Jellyfin entrance** (port 8096) serves Jellyfin apps such as Infuse,
  Findroid and Swiftfin. They get no Live TV and no files from storage sources.
- **The Audiobookshelf entrance** (port 13378) serves Audiobookshelf apps for
  listening to audiobooks.

Silo's apps work with Bloem as they do with Silo. They see everything Silo has
and none of Bloem's extras, because Bloem never changes what Silo's API means.
Bloem's own apps use the extras: Live TV, richer title pages
and server-side search. The web app uses only Silo's `/api/v2` and Bloem's
`/api/bloem/v2`.

Whichever entrance an app uses, a session sees only its own organization's
libraries, with its plan's and profile's limits. Apps find the server by its
address. On a home network Bloem can also announce itself so its own apps find it
by themselves; an administrator has to turn that on.

## How people sign in

![Account, profile and PIN in Bloem's and Silo's apps; account#profile in Jellyfin and Audiobookshelf apps](images/apps/sign-in.svg)

Every way in ends in one profile of one account. A profile has no sign-in of its
own; people always sign in to the account:

- **Bloem's apps, Silo's apps and the web app** sign in to the account with
  email and password, then ask who is watching, then ask for that profile's PIN
  if it has one.
- **Jellyfin and Audiobookshelf apps** have one username box and one password
  box, so the profile goes in the username as `account#profile` (for example
  `sam#Kids`), and a PIN goes after the password as `password#PIN`.

**Settings → Connect Apps** shows each viewer exactly what to type. An
administrator decides whether Jellyfin and Audiobookshelf apps may connect at
all; both are allowed by default.

**When a sign-in stops working.** If an organization ends its members' sign-ins,
for example when an administrator revokes all of an account's sessions, an app that
was already signed in is told its sign-in has ended the next time it asks for a
profile, and asks the viewer to sign in again.

## Signing in on an organization's own domain

![A made-up club member signs in on the club's domain, on another organization's domain where it is refused, and on an unregistered address; below, a sign-in through the OAuth provider returning to the domain it started on](images/apps/own-domain-sign-in.svg)

Each organization can be served on its own **domains**, its own web addresses, with
its own name, logo and colours. Its emails link to its **primary domain**.

- **On its own domain**, a member signs in as usual, and the pages show the
  organization's name and colours.
- **On another organization's domain**, the sign-in is refused, and the message says
  where to sign in instead.
- **An organization without a domain** signs in at the server's public address.
- **An address nobody registered**, such as the server's IP address, always lets
  people sign in, so an administrator can still reach the server.
- **Through the OAuth provider (Authentik)**, a sign-in or sign-out stays on the domain
  it started on. So each domain's callback addresses, and its `/login` page for
  sign-out, must be registered at the provider.

A domain decides only how pages look and where links point, never what an account
can reach: that always comes from the account's organization, and a refusal on the
wrong domain only sends the person to their own. A server
with only the default organization can register its public address as that organization's primary domain.

Bloem's phone and TV apps keep using the server's public address for their device
sign-in page.

## E-readers and ebook export

Viewers whose plan and profile permit downloads can also read ebooks in any **OPDS 1.2**
e-reader app or save a clean copy directly:

- **Personal OPDS 1.2 feed (`/api/bloem/v2/opds`).** Returns an Atom acquisition catalog of
  the selected profile's accessible ebooks (local and native-storage), complete with cover
  artwork, pagination and literal title search (`q`). It enforces the profile's organization,
  library scope, maturity limits and download permission on every request.
- **Clean-filename ebook export (`/api/bloem/v2/ebooks/{content_id}/export`).** Downloads an
  accessible ebook as an attachment with a sanitized title-based filename (preferring EPUB
  when multiple files exist, or taking a specific `file_id`), supporting `HEAD` and `Range`
  requests across both local and native-storage ebooks.

In the web app, fulfilled ebook requests offer a **Copy OPDS URL** action and a one-click
download copy.

## Remote control

Remote control is dormant: it has no routes, so nothing can send a command and the
server advertises it as off. The code is parked until native routes are built; the
rest of this section describes how it is designed to work.

Bloem lets an administrator, or a household's main profile, control a playing
app: pause, resume, seek, stop, change volume or audio and subtitle tracks, or
show a message. An app has to say which commands it accepts first, and is never
sent one it didn't list. A household's main profile reaches only its own
account's sessions; an administrator reaches the sessions in their scope and can
also end a session, with a reason.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Whether Jellyfin and Audiobookshelf apps may connect, their addresses, local network announcement, remote control of any session in scope. Each organization's domains and branding. |
| The storefront (Bloem HQ) | An organization's domains and branding, with a platform administrator's API key. |
| An account's main profile | Remote control of the household's own sessions. |
| Viewer | Which apps they sign in to. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Bloem's extras | `/api/bloem/v2` (`internal/api/router_bloem_client.go`) |
| Composed title pages | Watch documents (`watch_document_v1`) |
| Jellyfin entrance | Silo's `internal/jellycompat`, port `JF_PORT` |
| Audiobookshelf entrance | Silo's `internal/audiobooks/abs`, port `ABS_PORT` |
| Organization domains and branding | `internal/orgdomains`, table `bloem_organization_domains`, routes `/api/bloem/v2/admin/platform/tenants/{id}/domains` and `/branding`, capability `organization_domains_v1` |
| Refused on another organization's domain | `409 wrong_organization_domain` |
| A sign-in that has ended | `401` with reason `session_invalid` (`session_expired` on `/api/v2`) |
| Local network announcement | `_bloem._tcp` (`internal/lanadvert`), setting `lan.advertisement_enabled` |
| Personal OPDS 1.2 feed | `GET /api/bloem/v2/opds` (`BloemOPDSHandler.HandleOPDSFeed`, `internal/api/handlers/bloem_opds.go`) |
| Clean-filename ebook export | `GET` and `HEAD /api/bloem/v2/ebooks/{content_id}/export` (`BloemOPDSHandler.HandleExportEbook`, `internal/api/handlers/bloem_opds.go`) |
| Remote control | `internal/remote` |

## For developers

- **API:** [apps and clients](../bloem/api/apps.md): capabilities, server
  identity, Watch documents, people, item collections, personal OPDS 1.2 feed
  ([`GET /api/bloem/v2/opds`](../bloem/api/apps.md#get-apibloemv2opds)), clean-filename
  ebook export
  ([`GET /api/bloem/v2/ebooks/{content_id}/export`](../bloem/api/apps.md#get-apibloemv2ebookscontent_idexport)),
  federated adult bridge routes, and profile credentials. Domains and branding are on the
  [organizations API](../bloem/api/organizations.md) page. Remote control and profile
  sign-in have no routes.
- **Personal OPDS 1.2 feed and ebook export:** mounted on the native client surface
  (`internal/api/router_bloem_client.go`, handler `internal/api/handlers/bloem_opds.go`,
  OpenAPI declarations `internal/apiv2/bloem_native_opds.go`). Both routes enforce
  `BloemContentAccessFilter` (profile library scope, disabled libraries, maturity limits,
  playback and download permissions, returning `403 download_forbidden` when export is
  disallowed) and `Cache-Control: private, no-store` on the feed. Feed entries order EPUB
  acquisition links first and resolve cover URLs via `catalog.ImageResolver`; export serves
  local and native-storage ebooks with `Content-Disposition: attachment` and a sanitized
  title-derived filename (`sanitizeExportStem`, max 120 runes). Tests:
  `TestBloemOPDSFeedListsAccessibleEbooksAndPrefersEPUB`,
  `TestBloemOPDSFeedOmitsCoverAndLanguageWhenAbsentAndPaginatesStartIndex`,
  `TestBloemOPDSFeedDeniesWhenDownloadForbidden`,
  `TestBloemExportEbookUsesPreferredEPUBAndCleanAttachmentFilename`,
  `TestBloemExportEbookRejectsInvalidFileIDAndDownloadDenied`
  (`internal/api/handlers/bloem_opds_test.go`).
- [How the federated adult bridge works](bloem-adult-bridge.md): the optional isolated adult
  sidecar, four-tier default-deny funnel, and `#ticket=` SSO launch flow.
- [Organization domains and branding](bloem-organization-domains.md): host
  resolution, the sign-in check (`409 wrong_organization_domain`, "This account signs
  in at https://<primary domain>."), the OAuth callbacks and post-logout `/login` each
  domain must register at the provider, and the limits (device sign-in at `/activate`
  and `/api/v2/system/identity` stay on the public URL). Migration
  `20261101055208_bloem_organization_domains`.
- [Security foundation](bloem-security-foundation.md): a session that predates its
  organization's revocation is ended by the viewer-access gate with `401`
  `session_invalid` (`session_expired` on `/api/v2`), so its refresh is refused and the
  client signs in again (`internal/api/bloem_org_session_revocation.go`).
- [Bloem native client surface](bloem-client-surface.md): why Bloem-only features
  live under `/api/bloem/v2`.
- [SDK compatibility and contract generation](bloem-sdk-compatibility.md): the
  generated Kotlin and Swift types.
- [Protocol compatibility](bloem-protocol-compatibility.md): Silo's Jellyfin and
  Audiobookshelf servers in Bloem.
- [Admin remote control](admin-remote-control.md) and the
  [LAN service advertisement](../specs/lan-service-advertisement.md).

The pictures are SVG files under `images/apps/`, drawn by
`scripts/bloem/pictures/apps.py` through `scripts/bloem/draw-pictures.py`. Redraw
them there, not by hand.
