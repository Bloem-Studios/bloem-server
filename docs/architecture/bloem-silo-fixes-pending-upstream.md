# Silo fixes Bloem carries until they go upstream

> **Provenance and status.** Added 2026-11-29 after a read-only audit of the live server found
> problems in code Bloem shares with Silo. The project owner chose to fix them in Bloem first
> and send them to Silo later. Each one is a declared seam in `contracts/seams.txt` marked
> "upstream candidate (2026-11-29 production audit)". Remove a fix here when Silo takes it.
> Since 2026-12-09 Bloem no longer adds fixes of this kind for problems stock Silo has too:
> see [Problems Bloem leaves for Silo to fix](#problems-bloem-leaves-for-silo-to-fix).

Bloem normally leaves Silo's code alone, so upstream merges stay easy. These fixes are the
exception: they touch Silo's files because the problem is in Silo's code, and each is small
enough to offer back to Silo as its own pull request.

## What each fix does

1. **Sign-in tells a new device what it may do.** When someone signs in with a QR code, a
   single-sign-on button, a network identity, a demo account or a new registration, the server
   now works out the account's permissions inside the account's own organization, as password
   sign-in already did. Before, the first answer to such a device listed no permissions and no
   downloads until the app reloaded the account.
2. **No other site can frame the web app.** The page's security policy now says
   `frame-ancestors 'self'`, so another site can't show the app inside a frame and trick
   someone into clicking it.
3. **The sign-in page fits a phone.** A long sign-in provider name now wraps inside its button
   instead of running off both sides, and the card uses less padding on narrow screens.
4. **A person leaving a page is not an error.** When someone leaves before the taste-picker
   cards load, the server logs it quietly instead of as an error.
5. **Old scan history is cleared.** Finished scans older than the autoscan history window
   (30 days by default) are deleted with the autoscan events. Before, every scan since the
   server started was kept: about a million rows on production.
6. **The artwork sweep rests when it has nothing to do.** Silo re-checks all artwork every 15
   minutes for images that still need a larger size. Some images can never be fetched again,
   so the check never ends. After a check that finds nothing it can queue, Bloem now waits 6
   hours before the next one.
7. **A hung or failing mount no longer hangs playback.** Before starting to play a file, Silo
   checks that the file is there. When the storage under it hung, that check waited as long as
   the storage did, and the viewer's request waited with it. When the storage answered with an
   input/output error, the viewer got a plain server error. Now the check gives up after 3
   seconds, and an I/O-type error (`EIO`, `ENOTCONN`, `ESTALE`, `ETIMEDOUT`, `EHOSTDOWN`) counts
   as storage trouble. Either way the viewer gets a "try again" answer (`503 source_unavailable`
   with `Retry-After: 5`), the file is not marked missing, and the session stays open. The
   server also remembers which library folder is in trouble, so the next request under it
   answers at once without touching the storage (see `bloem-storage-fallback.md`). A file that
   is really not there (`ENOENT`) behaves as before: Silo marks it missing and answers "not
   found". After such an answer the server checks the folder once in the background, and only
   marks it when the folder is unreachable or empty, which is how a lost mount looks. A
   request that the viewer cancelled marks nothing.
8. **Imports and downloads stay inside the profile's libraries.** Added after the 2026-12-09
   security audit. A history import or a webhook-sync delivery matches provider IDs that its
   source chose against the whole catalog. An item the target profile may not open (a library
   outside its allowlist or its organization's, a disabled library, a title above its maturity
   limits) now gets no watch state, favorite, rating or watchlist entry, and is reported
   exactly as an ID the catalog lacks, so a run summary or webhook event log cannot reveal that
   it exists. An offline download that names a file in a library the profile may not open is
   refused, and every subtitle of a download, embedded ones included, is served only while its
   file sits in a library the profile may open.
9. **Catalog events reach only viewers of their library.** The realtime events socket sent
   every catalog change (titles matched, libraries scanned) to every signed-in viewer, even
   for libraries the viewer's profile, or on Bloem the viewer's organization, cannot open.
   Catalog events now name their library, and a viewer who is not an administrator gets one
   only when that library is in the access scope the connection was opened with. An event
   that names no library reaches only a viewer whose libraries are not limited. Added
   2026-12-09 from a security audit; its seams say "security fix (2026-12-09 audit)".

## Problems Bloem leaves for Silo to fix

On 9 December 2026 the project owner decided that Bloem does not patch a security problem in
Silo's code when stock Silo has the same problem. Bloem takes Silo's fix in an ordinary merge
if Silo makes one. When the project owner asks, the problem is reported to Silo privately
through GitHub's private vulnerability reporting; it is never raised in public. Every change to Silo's code makes
later merges harder, and a fix only Bloem carries drifts away from the one Silo ships.

Bloem still fixes a problem itself when Bloem's own features expose it: one organization
reaching another's data, Bloem's playback policy, `.strm` files, native storage. Silo has no
organizations, so it will never fix those. Such a fix lives in a Bloem-owned file, with at
most one added hook line in Silo's file. Fixes 8 and 9 above stay for that reason: on Bloem
the leak they close crosses organizations.

## Example

Example Media's household member opens the TV app and signs in by scanning the QR code with
their phone. The TV's first answer from the server now says downloads are allowed, as their
access group says, so the download button shows at once instead of after the next app start.

## Who can change what

| Who | What |
|---|---|
| A server administrator | The autoscan history window (Admin → Settings, `autoscan.events_retention_days`), which also decides how long scan history is kept. |
| Nobody, per server | The other fixes. They follow the rules above. |
| The project owner | Whether a problem in Silo's code is fixed in Bloem or left to Silo. |

## Words used in the code

| Word | Meaning |
|---|---|
| Seam | A Silo-owned file Bloem may change, listed in `contracts/seams.txt`. |
| Login policy context | The context a sign-in response resolves the account's policy in: the account's own default-organization tenant (`bloemLoginPolicyContext`). |
| Ladder sweep | Silo's pass that regenerates cached artwork missing the newest image size (`RunLadderBackfill`). |

## For developers

- **Sign-in policy:** `bloemLoginPolicyContext` (`internal/api/handlers/bloem_login_policy.go`)
  now also wraps `DemoLogin`, `NetworkSignIn` and `OAuthUserView` (`auth.go`), `tokenPairView`
  (`auth_registration.go`) and the token branch of `PollDeviceLogin` (`auth_device.go`).
  Without a viewer tenant the policy still fails closed.
- **Framing:** `frontendContentSecurityPolicy` in `internal/server/frontend.go` ends with
  `frame-ancestors 'self'`. The edge leaves frame options to each app on purpose.
- **Sign-in layout:** `web/src/bloem/auth-card.css`, imported by `web/src/pages/Login.tsx`. The
  provider `Button` carries the `bloem-sso` class.
- **Cancelled requests:** `bloemErrorLevel` (`internal/api/handlers/bloem_log_canceled.go`) picks
  debug for `context.Canceled`; `TasteSeedItems` logs with it.
- **Scan history:** `autoscan.Repository.BloemPruneScanRuns`
  (`internal/autoscan/bloem_scan_run_retention.go`) runs from the autoscan event cleanup task
  with the same cutoff, in batches of 1,000 (at most 200 per run). It keeps a run that is
  accepted or running, each library's newest run, and any run named by
  `media_files.first_seen_scan_run_id`, `media_files.held_episode_first_seen_scan_run_id` or
  `episode_libraries.first_seen_scan_run_id`. Test:
  `TestBloemPruneScanRunsKeepsNewestReferencedAndActiveDB`.
- **Ladder sweep:** `bloemLadderIdleGate` (`internal/taskmanager/tasks/bloem_ladder_idle.go`) is
  per server and in memory. A restart checks again at Silo's pace.
- **Not changed:** the audit's unused indexes stay. Every one has code paths that can use it
  (rare filters, the Postgres search fallback, admin lookups), so dropping them would trade disk
  for slow paths.
- **Storage preflight:** `bloemStoragePreflight` (`internal/api/handlers/bloem_storage_preflight.go`)
  is one hook in `preflightPlaybackFile` (`playback_missing.go`), after the native-storage hook.
  With no `storagetrouble` tracker installed it does nothing and Silo's stat runs unchanged.
  `playbackFilePreflightError` gains an `unavailable` flag that does not wrap `os.ErrNotExist`,
  so the stream handler keeps the session. `writePlaybackFilePreflightError` answers it with
  `writePlaybackSourceUnavailable`. Folder lookup for a failing file runs off the request path
  (`StorageFolderResolver`, set in `cmd/silo/bloem_storage_trouble.go`). Tests:
  `bloem_storage_preflight_test.go`.
- **Import and download scope:** `historyimport.ProfileAccessFunc` is installed on the history
  import and webhook-sync services in `internal/api/router.go`
  (`bloemImportProfileAccess`, `internal/api/bloem_import_profile_access.go`). It resolves the
  profile through `policy.TenantViewerResolver` (`SkipPINVerification`, `ContentAccessOnly`) and
  checks items with `FilterAccessibleContentIDs`. A match it refuses is matched again through
  `Matcher.ScopedTo`, which hides those items, so the reason is the one an absent ID gets; a
  scope that cannot be resolved interrupts the run or fails the delivery. Downloads:
  `resolveFile` and `ServeSubtitle` call `bloemFileInViewerLibraries`
  (`internal/downloads/bloem_policy.go`). Tests: `bloem_profile_access_test.go` in
  `internal/historyimport`, `bloem_profile_access_db_test.go` in `internal/webhooksync`,
  `bloem_file_library_scope_test.go` in `internal/downloads`.
- **Catalog event audience:** `events.Envelope.LibraryID` and `PublishOptions.LibraryID`
  (`internal/events/types.go`), copied by `Hub.PublishJSON` and relayed with the envelope's
  JSON; the `notifications.Hub` catalog publishers and `publishEventMetadataUpdate` set it.
  `catalogEventInScope` (`internal/api/handlers/events_ws.go`) filters each non-admin
  connection against `access.GetScope` of the validated socket context. Tests:
  `bloem_events_catalog_scope_test.go`.
