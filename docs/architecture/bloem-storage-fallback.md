# Storage trouble and fallback copies

A library's files can sit on storage that fails: a network mount that hangs, a disk that
returns errors, a mount that is gone and leaves an empty folder. This page says what the server
does about it, and how a second copy of the media can keep playing while the first is down.

The server does not assume a storage system. It sees folders, native storage plugin locations,
and files, and what happens when it reads them.

![Trouble detection, fallback and recovery: healthy primary, trouble confirmed with 64 KiB read, fallback plays, 20-second auto-recovery](images/storage-fallback/failover-lifecycle.svg)

## What it does

1. **It learns from real failures.** It does not poll healthy storage. When nothing is wrong,
   the server does no extra storage work at all.
2. **It stops asking broken storage.** A request for a file under a folder in trouble gets a
   "try again" answer (`503 source_unavailable`, `Retry-After: 5`) at once, without touching
   the storage. The file is not marked missing, the session stays open, and the catalog keeps
   its entries.
3. **It plays a second copy when there is one.** A library can list fallback roots. A file under
   one is a hidden copy of an episode or movie. When the main copy can't play, the copy plays
   in its place.
4. **It recovers by itself.** Only folders in trouble are checked again, every 20 seconds. When
   one answers, the server clears it. It rescans that folder only when files there may have
   been lost (see [Recovery](#recovery)).

## How a folder gets marked

A library folder (root) goes into trouble when a real request shows it failing:

- the playback check of a file times out (3 seconds), or fails with `EIO`, `ENOTCONN`,
  `ESTALE`, `ETIMEDOUT` or `EHOSTDOWN`;
- a file is not found, and a one-time background check of its folder finds the folder
  unreachable, or empty (the sign of a lost mount). A not-found answer alone marks nothing,
  because one deleted file is not an outage. The file is marked missing as before.

The filesystem root `/` is never marked: it would put every path in trouble.

A single file goes into trouble only on evidence that its data won't read. Two kinds of report
count, and each must be confirmed first:

- A player's failure report (a replan) counts only when it says the stream stopped arriving.
  From the web player: `browser_engine_read_failed`, `browser_engine_startup_timeout` or
  `startup_timeout`. From Android and Android TV: `transport_stall`, `http_failure` or
  `source_unavailable`. From Apple: `playback_error` or `network_degraded`. Codec, render and
  plan failures are routine on healthy files and never count.
- A transcode segment that timed out counts only when the encoder made no progress at all
  during the wait. An encoder that is restarting, or that is a new generation still starting
  up, does not count. On a transcode node the node does not judge the file itself. It answers
  the segment with the header `X-Bloem-Transcode-Input-Stalled: 1`, and the API server that
  relays the segment strips the header and reports the session's file.

Each playback session counts once per file. A client that retries, or walks down its fallback
ladder, cannot reach the threshold alone. There is one exception: once a read check has
returned a storage error for a file (not a hang), a second failure report (replan) from the
same session for that file counts too. Hangs still need two different sessions, and segment
timeouts still count once per session.

Every reported failure is then checked by a quick read of that file (64 KiB), off the request
path. If the storage returns an error, the failure counts at once. If the read is still
blocked after 15 seconds, it counts as hung. At most 8 such reads run at once. When all 8 are
busy, a read already hung on the same storage folder vouches for other files on that folder.
Otherwise the report is dropped, and a warning is logged.

When 2 confirmed failures from different sessions land within 2 minutes, the file is in
trouble for 10 minutes, and its entry expires on its own. The next play uses the fallback copy.
A confirmed failure also checks the file's folder in the background, and marks it only if that
check fails.

## Recovery

An empty folder does not count as recovered. It stays in trouble until it has files again.

When a folder answers again, the server rescans it only when files there may have been lost:
a file under it was marked missing during the trouble, or the folder was marked because it was
empty (`empty_root`) or not found (`not_found`). If the server cannot tell, it rescans. After a
short blip that marked nothing, the trouble just clears, and healthy storage is not walked.

## Fallback roots

![Native storage fallback roots: primary disk roots mixed with mirrored and substitute Infinidysk plugin locations, hidden while primary is healthy and taking over during trouble](images/storage-fallback/native-fallback-flow.svg)

The server setting `bloem.fallback_roots` is a JSON array. Each entry names either a
**filesystem path** or a **native storage source** (such as `bloem.storage.infinidysk`):

```json
[
  {"library_id": 2, "path": "/mnt/copies/movies"},
  {"library_id": 2, "source_key": "00000000-0000-4000-8000-000000000001", "mirrors_prefix": "/mnt/media"},
  {"library_id": 2, "source_key": "00000000-0000-4000-8000-000000000002"}
]
```

Each entry must set exactly one of `path` or `source_key`:

- **Filesystem entry (`path`):**
  - the path must be absolute and not `/`, and no root may equal or contain another;
  - the library must exist and be a movie, TV or mixed library, and must not already be a
    storage-only library;
  - the path must not belong to another library, and must not lie inside, or contain, one of
    the library's own paths.
- **Native storage entry (`source_key`, optional `directory_id` and `logical_path`):**
  - `source_key` must be an enabled platform-owned native storage source whose declared media
    kinds include the library's kind (for example `series` or `movies`);
  - the library must be a movie or TV library (`movies` or `series`);
  - `directory_id` defaults to the source's root directory (`root`); two entries on the same
    source may not overlap across libraries;
  - because `library_storage_locations` enforces `UNIQUE(source_key, folder_id)`, use separate
    sources when one library needs both a mirrored fallback root (`mirrors_prefix`) and a
    substitute fallback root on the same backend (for example `infinidysk_mirror_tv` and
    `infinidysk_sub_tv`).

A root that fails a library check is rejected with a logged warning; the others are still
registered, and the rejected one is registered once the libraries allow it. A filesystem path
that is already a path of the same library counts as the administrator's own: it stays an
ordinary library path, and stock Silo lists its files as ordinary versions.

The server registers each filesystem root in `media_folder_paths` (tracked in
`bloem_fallback_root_paths`) and each native storage root in `library_storage_locations` +
`bloem_storage_selected_roots` (tracked in `bloem_fallback_storage_locations`), and removes
only the entries it added. A root taken out of the setting is retired: it stays hidden until
the library has no files under it. Editing a library's folders in the admin UI preserves
active fallback storage locations automatically. Adding a native fallback root queues a
library-mode scan (`ModeLibrary`) rather than a filesystem subtree scan, and every node
follows the database so all nodes agree.

Native fallback files are cataloged under location-scoped keys
`bloem-storage:<location_id>/<sha256>`, which lets `pathscope.DescendantRange` isolate them
across hiding SQL, background-read skipping, and Silo handover without colliding with ordinary
native storage locations.

A fallback copy has to be matched to the same episode or movie by the normal scan, unless its
root mirrors a library folder (see [Mirrored copies](#mirrored-copies)).

Where the copies come from is up to the operator. They can be local files, symlinks into
another mount, or a native storage plugin such as `bloem.storage.infinidysk` that reads
straight over HTTP Range requests with no rclone or FUSE mount.

## Mirrored copies

A root—filesystem or native storage—can name the primary folder it mirrors:

```json
[
  {"library_id": 2, "path": "/mnt/copies/mirror-tv", "mirrors_prefix": "/mnt/media"},
  {"library_id": 2, "source_key": "00000000-0000-4000-8000-000000000001", "mirrors_prefix": "/mnt/media"}
]
```

Then the copy at `/mnt/copies/mirror-tv/<rel>` (or at provider logical path `<rel>` inside
the native storage root) stands in for the primary at `/mnt/media/<rel>`. `mirrors_prefix` is
optional; it must be an absolute path that is not a fallback root and does not lie inside one.
An entry without it is stored and treated as a substitute root whose files are probed and
matched as usual.

**A root with `mirrors_prefix` must hold only exact releases of its primaries: byte for byte
the primary's file.** The copy's media info is copied from the primary, not read from the copy,
so a different release there would be described as the primary. Put other releases (substitutes)
under a separate root without `mirrors_prefix`; their files are probed and matched as usual. As
a guard, a copy whose size differs from its primary's by more than 1% is treated as not mirrored
and probed (an exact release has the primary's size exactly).

When a scan finds a new file under such a root, or a file whose row was marked missing and has
come back (a copy loaded again after a rollback), it looks up the primary's row by that path. If
the primary is a file of the same library, is not an extra, has a complete probe, and has the
copy's size within 1%, the copy is cataloged from the primary's row and is never read. A copy
that comes back keeps its row:

- It joins the primary's item and episodes, with the primary's season and episode, its
  multi-episode range, its edition and its parts. Hiding and hand-back pair the two as they pair
  a normally matched copy. The copy's root and group identity come from its own path, as for any
  file.
- It takes the primary's media info: streams, duration, chapters and container. Its
  `probe_source` is `mirror`.
- Its size and modification time are its own (from `stat` on filesystem roots, or from the
  storage provider's listing metadata on native storage roots—never a byte read). When its size
  differs slightly from the primary's, its bit rate is the primary's scaled to its own size.
- It gets no OSHash, so no S3 markers are looked up for it.

A later scan finds the row complete and leaves the copy alone. Any other new file is probed and
matched as usual: one under a root without `mirrors_prefix`, or one whose primary has no row
(yet: a primary new in the same scan may not), is in another library, is not fully probed, or
differs in size by more than 1%.

## Hiding

While an item's main copy is present, readable by the viewer, and not in trouble, its fallback
copy is invisible. It is not a version, default, edition, download choice, quality or bandwidth
alternate, play target or new arrival. Counts, badges and `MediaSourceCount` leave it out too.
The viewer's quality cap never lets a hidden copy through.

When the item has no healthy main copy, the fallback copy shows as its ordinary version. A main
copy in trouble is then hidden in its turn, so the item shows one version, the copy, until the
trouble clears and the main copy hides the copy again. When the copy is in trouble too, missing,
or out of the viewer's reach, the main copy stays: an item never loses its last version.

A multipart item is judged part by part. A copy stands in only for the part it covers (a
whole-file copy covers every part), and a main part in trouble is hidden only while a copy of
that part is actually shown, so no part is left without a file.

Listings, counts and badges consider a folder in trouble only in libraries that have a fallback
root, since only there can a copy stand in. Elsewhere the version lists stay as Silo shows them.
Playback still sees every folder in trouble: the start check answers 503 and retries there too.

## Playing the copy

When a playback start or replan names a file that is missing or in trouble, the server plays the
item's fallback copy in its place. This holds for a file already marked missing too, so a start
from a remembered file (continue watching, a link) plays the copy. Audio and subtitle choices
move with it, and the viewer's access checks still apply. A seek during an outage moves to the
copy at the same position.

It works the other way too, within limits. When a start or replan names the fallback copy (a
stale page, a session that began during the outage, a cached id), the copy gives way to a
primary only when that primary may stand in for it:

- on a replan, the file the session first asked for, tried first;
- otherwise a primary of the copy's own edition (`theatrical_cut` counts as `theatrical`) that
  presents the item the same way: the same presentation kind where both name one, the same
  episodes (a double episode returns only to the double), and, where both are cut into parts,
  the same part of as many parts. The presentation group is not compared, because it comes from
  the file name and a copy is grabbed under another release name than its primary. A copy that
  names no edition matches only when the item has a single edition; with two or more it cannot
  tell which cut it holds, and it stays. The editions are counted over every primary in the
  viewer's libraries, whatever the viewer's quality cap, so a 4K cut above the cap still counts.
  The cap applies only to the primary that plays: when the only primary of the copy's edition
  is above it, the copy plays;
- for a whole-file copy of a multipart item, part 1 only. A start returns to part 1. A replan
  returns only while the position lies inside part 1, where the copy's clock and part 1's
  agree; past it the session stays on the copy.

That primary must also be present, open to the viewer, pass its check, and read: before the
copy is left, the server reads 64 KiB of the primary, near the session's position, and waits
at most 3 seconds. A read that errors or does not answer in time keeps the copy. On a replan,
a read that fails by the per-file signal rules (a storage error at once, or still blocked after
15 seconds) also counts as that session's confirmed failure of the primary. Storage that lists
its files but won't read them thus does not pull a working session back to a dead primary once
the primary's trouble has expired, except through a quality or output change (see Known gaps). A primary already in trouble is passed over before anything
touches it, so a probe never waits on hung storage.

When no primary qualifies, the copy plays, so another edition is never played or saved in its
place. The requested id stays as the client sent it; only the file that plays changes. When the
copy fails and a qualifying primary reads, that primary plays as well; with none, and no other
copy, the replan answers `dependency_unavailable` as below.

A copy is never saved as the viewer's preferred version.

With no copy, a start answers `503 source_unavailable` and a replan answers
`dependency_unavailable`, so the client tries again.

## Background jobs

A fallback root's files can sit on storage where every read costs, such as a copy streamed from a
remote provider. The server reads each new copy once, when the scan probes its header. After
that it reads a copy only when someone plays it. The background jobs that read a file ahead of
any viewer leave copies alone. Each job checks `fallbackroots.SkipsBackgroundReads(path)`, or its
SQL form when the job is queued by one SQL statement:

- **Seek previews** (trickplay). The reconcile's add step queues no `media_file_trickplay` row
  for a copy. A row that exists anyway (it predates the root, or an administrator regenerated
  the item) is released unread when a worker claims it, and is claimed again after an hour.
- **Chapter and marker images.** A request for a copy, from the backfill, a detail page or a
  playback, is dropped before the file is read. The copy is deferred for 30 days with no failure
  counted, so the backfill list moves on to other files.
- **Intro and credits detection.** No candidate list holds a copy: the nightly pass, a season
  group, the lazy analysis a playback starts, the silence refinement and the movie credits pages.
  A movie page or silence list that copies thinned out is filled from further down the list, so
  the copies never starve the primaries behind them.
- **Subtitle prefetch.** The next episode's file is the version the catalog shows
  (`catalog.HideFallbackVersions`): its primary while the primary is healthy, whatever the files'
  ids, and the copy only while it stands in for a primary in trouble.
- **The duration packet scan.** When a header gives no duration, the scan's probe of a primary
  file scans every video packet to measure it. The scan's probe of a copy skips that scan and
  stores the duration as unknown, and later scans do not probe the copy again for that gap alone.
  Playback's repair probe of a copy being played still measures it.

The scan's probe still runs on a copy: the header, the first video frame's side data, and the
Matroska track list. Some jobs are not gated: those that read a single frame (an extra's card
image, a movie's generated poster), and those that follow a person's request or a playback of
the copy itself (an AI subtitle, an offline download, the automatic sync of a subtitle played on
the copy, the subtitle prefetch of a copy being played). With no fallback root, every job runs as Silo runs it.

## Scans of a fallback root that hangs

A fallback root can sit on storage that hangs instead of failing: a network or FUSE mount whose
server is gone answers each lookup after seconds, or never. A scan that looked up every copy
would then stall in proportion to the number of copies, and the library's other roots would wait
behind it. So a scan never waits on a fallback root for long:

- Before it walks a fallback root, a scan asks `fallbackroots.Reachable`: one `stat` of the root,
  waited on for at most 2 seconds, the answer kept for 30 seconds. A `stat` that is still
  blocked is left to finish on its own; a later check waits on it again rather than starting a
  second one.
- A root that is a folder of links into such a mount stats fine while every link hangs. Every
  lookup a walk makes under a fallback root (a directory listing, an `lstat`, a link's
  resolution and its target's `stat`) and each copy's `stat` before its probe is bounded the same
  way (`fallbackroots.Lookup`). The first one that does not answer within 2 seconds, or fails
  with `EIO`, `ENOTCONN`, `ESTALE`, `ETIMEDOUT` or `EHOSTDOWN`, marks the root as not answering
  for 30 seconds and ends its walk.
- A root that is not answering is skipped for this scan, as an unreachable library root is: it
  is not walked, nothing under it is marked missing or deleted, what its walk had listed is
  dropped, and the scan logs it once. It shows in the scan's unreachable roots and the library's
  `dead_root` warning. The library's other roots scan as before.

A scan of a library with a dead fallback root costs about 2 seconds for that root, and nothing
for the next 30 seconds of scans. With no fallback root, scans run as Silo runs them.

## Seeing it

`GET /api/bloem/v2/admin/platform/storage/status` is open to platform administrators only. It
reads memory and never touches the storage, so an alert can poll it:

```json
{"healthy": false,
 "folders_in_trouble": [{"library_id": 2, "root": "/mnt/media", "reason": "eio",
                         "since": "2026-12-03T10:00:00Z", "last_check": "2026-12-03T10:00:20Z"}],
 "files_in_trouble": 0,
 "fallback_roots": [{"library_id": 2, "path": "/mnt/copies/movies"}]}
```

`healthy` is false while any folder is in trouble. Files in trouble are counted, not listed.
Without a running tracker it answers healthy with empty lists. It reports what the node that
answers has learned, not the whole cluster (see Known gaps).

In the Platform administrative context, the **Storage sources** panel renders a live **Storage &
fallback health** card (`StorageHealthCard.tsx`) backed by this endpoint. It shows the overall
status badge, counts of troubled folders, troubled files and fallback roots, details of any
troubled folders, an expandable list of configured fallback roots, a refresh control and a
**Download support bundle** button.

### Redacted platform support bundle

`GET /api/bloem/v2/admin/platform/storage/support-bundle` is open to platform administrators only
(`Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff`). Passing `?download=1` or
`?download=true` sets `Content-Disposition: attachment; filename="bloem-support-bundle.json"`. It
returns a secret-free JSON snapshot combining:

- `generated_at` (UTC timestamp) and `redacted: true` (secrets, credentials and environment values
  are always excluded);
- `runtime`: non-sensitive Go process telemetry (`go_version`, `goos`, `goarch`, `num_cpu`,
  `num_goroutine`); and
- `storage`: the same in-memory `BloemStorageStatus` report returned by `/storage/status`.

## Monitoring

The same status is served as Prometheus gauges on the operator metrics listener, the opt-in
address in `SILO_METRICS_LISTEN` (`GET /metrics`). The public API does not serve them, and
monitoring needs no administrative token. With `SILO_METRICS_LISTEN` unset there is no listener
and nothing changes.

| Gauge | Value |
| --- | --- |
| `bloem_storage_folders_in_trouble` | The number of entries in the endpoint's `folders_in_trouble`. |
| `bloem_storage_files_in_trouble` | The endpoint's `files_in_trouble`. |
| `bloem_storage_fallback_roots` | The number of configured fallback roots (0 with none). |
| `bloem_storage_status_up` | 1 when the status was computed for this scrape, 0 when it was not. |
| `bloem_storage_last_scrape_timestamp_seconds` | The Unix time, in seconds, the status was computed. |

Each scrape computes the status from memory with the endpoint's own function, so the values
are never older than the scrape and nothing runs between scrapes. The computation gets 5
seconds. When it fails, panics or runs out of time, the scrape carries only
`bloem_storage_status_up 0` and the timestamp. The three trouble gauges are left out rather
than reported as 0, so a consumer that reads a missing trouble series as "unknown" never takes
a failure for health. A computation still stuck from an earlier scrape fails the next scrape at
once instead of starting another.

The gauges are registered when the server starts its storage trouble tracker
(`cmd/silo/bloem_storage_trouble.go`), and the collector is
`internal/api/handlers/bloem_storage_metrics.go`. Like the endpoint, they report what the node
that serves them has learned.

## Switching storage

A switchable database can be handed between Bloem and stock Silo
([silo-backend-switching.md](silo-backend-switching.md#fallback-roots)). Stock Silo knows
nothing of fallback roots: it would scan them and list every copy as an ordinary version
anyone can pick.

- `silo silo-switching prepare`, run with Bloem stopped, withdraws the fallback roots Bloem
  added from their libraries and removes their copies from the catalog. While Silo serves there
  is no fallback.
- When it has fallback work to do, it refuses while a movie or episode has only a fallback
  copy in its library, because stock Silo's first scan would remove that item. It lists the
  titles. Pass `-accept-fallback-only-items` to go ahead.
- In the same case it refuses while any node has sent a heartbeat in the last 2 minutes,
  because a running Bloem node adds the roots back within seconds. Pass `-allow-running-nodes`
  to go ahead.
- `silo silo-switching resume` adds the withdrawn roots back and queues a scan of each, so the
  copies return, hidden as before. Bloem runs it itself when it starts.

A root that was already the administrator's own library path stays one, with its files.

## Known gaps

- A disk that lists its folders but won't read file data raises no folder alarm. Such a failure
  is caught only through per-file signals, each confirmed by a read check. It takes two
  sessions, or for a confirmed storage error a second report from the same session (see
  above). Until then each file's first failures still show the viewer an error.
- The tracker lives in memory, on each API node. Nodes do not share what they learned: one
  node can have a folder in trouble while another still tries it. A restart forgets what the
  node learned, and it learns it again from the next failures.
- The status endpoint reports only the node that answers the request. Behind a load balancer,
  poll every node to see the whole picture.
- Trouble is found by playing. A file nobody plays is not checked.
- Only the v3 playback start and replan play the fallback copy. Other ways to start playback
  do not, such as the Jellyfin-compatible API (`internal/jellycompat`), whose clients name a
  file by `MediaSourceId`. There a missing or failing primary is answered as before this
  feature.
- A transcode node's stall reaches the core only when the core relays the node's segments: the
  API-egress route, `relayToTranscodeNode`, which is how production runs today. Three paths do
  not report: a node segment served directly to the client (direct node media), the
  Jellyfin-compatible HLS relay (`internal/jellycompat/streams.go`), and a proxy node's relay
  (`internal/proxy/server.go`). The last two pass the `X-Bloem-Transcode-Input-Stalled: 1`
  header through to the client unread. It is harmless, carries no data, and was left in place
  so no new seams were needed.
- The `X-Bloem-Transcode-Input-Stalled` header is not declared in the node streaming protocol
  description (`internal/transcodenode/streaming_protocol.go`, a Silo file). Declaring it would
  add a seam.
- The core checks a node's stall by reading the file through the core's own mount. A node whose
  own mount hangs while the core's reads fine never puts the file in trouble. That is intended
  (the preflight decides by the core's view), but a mount failure on the node alone stays
  invisible to this signal.
- A node stall is put on the playback session's current file, looked up when the stall arrives.
  If a replan moved the session to another file in between, the signal names the new file. The
  read check is the guard here.
- Some client classifications are broad. Apple's `playback_error` also covers a profile the
  device can't play, and Android's `http_failure` covers any HTTP error status. Each such report
  costs one bounded 64 KiB read, and nothing counts unless that read errors or hangs.
- A second report from the same session counts only once a read has already returned a
  storage error. If the session's second replan arrives while that read is still running, it
  is dropped and does not count.
- A start that names the copy also reads the primary before leaving the copy. On healthy
  storage that is one 64 KiB read; on a disk that is spun down, the read can miss its 3 seconds
  and that one start plays the copy.
- A session on a whole-file copy of a multipart item stays on the copy once it is past part 1,
  even after the parts recover, until a new start.
- A start that names a whole-file copy of a multipart item returns to part 1 whatever its start
  position. A resume on the copy's clock past part 1's end (a `last_file_id` or a cached id) is
  then applied to part 1: the start position is resolved after the preflight that picks the
  file.
- Silo's own replan for a quality or output change (`playback_v3.go`, the intent-change branch)
  returns a session to the primary it asked for on that file's check alone, before the Bloem
  preflight runs, with no read of the primary's data. Once the primary's trouble has expired, on
  storage that lists its files but won't read them, such a replan can move a session from the
  copy back to the dead primary, where it stalls until the next failure report.
- An edition is compared by key, and a copy's key can come from a release-name heuristic
  (`REMASTERED`, `IMAX`, `EXTENDED`). Such a labelled copy of a single-edition item whose primary
  carries no edition key does not match that primary, so a start that names the copy plays the
  copy while the primary is healthy.
- A copy hands back only to a primary covering exactly the same episodes. A single-episode
  copy beside a double-episode primary (or the reverse) keeps playing from fallback storage
  after recovery, and if that copy fails while the primary is healthy, the replan answers
  `dependency_unavailable` instead of moving to the primary.
- The editions a copy is checked against come from the item's present files. A primary already
  marked missing is not among them, so with the theatrical primary missing and the extended
  primary healthy, an unlabelled theatrical copy matches the extended cut as the only edition.
  Movie coverage is off at launch.
- A mirrored copy takes its media info from its primary. A different release of about the
  same size (within 1%) misplaced under a `mirrors_prefix` root would be cataloged with the
  primary's streams, resolution and languages, and playback would plan with them while the copy
  stands in. Keeping such roots to exact releases is the operator's job.
- A mirrored copy whose row is present but whose size or modification time changed (its link
  replaced) is probed as usual; only a new file and a row marked missing that comes back are
  cataloged from the primary.
- Multipart copies (not produced by Sonarr or Radarr): editions are counted after the part
  filter, and a part-to-part return ignores the position, so a resume on part 2 or later can
  land off by the difference in where two releases split.

## For developers

- **Trouble tracker:** `internal/storagetrouble` (`Default()`, `Snapshot()`, `TroubledFiles()`).
  `cmd/silo/bloem_storage_trouble.go` installs it, resolves a failing file to its folder, and
  queues the recovery rescan (`storage_recovered`, subtree mode) when `bloemStorageNeedsRescan`
  says files may have been lost.
- **Per-file signals:** `internal/api/handlers/bloem_playback_failure_signals.go` (the replan
  classifications, the read check, `bloemRelayedSegmentStall` for a relayed node segment). A
  transcode node sets the stall header in `internal/playback/bloem_segment_timeout.go`
  (`ReportStalledInput`), wrapped in by `cmd/silo/bloem_transcode_node_signals.go`.
- **Preflight:** `internal/api/handlers/bloem_storage_preflight.go`; see
  `bloem-silo-fixes-pending-upstream.md`.
- **Fallback roots:** `internal/fallbackroots` (registry, sync, watcher, library-edit guard);
  the switch to stock Silo is `internal/fallbackroots/silohandover`.
  Hiding is `catalog.HideFallbackVersions(For)` in Go and one condition in
  `mediaFileAccessConditions` for SQL. Silo files carry one-line hooks, declared in
  `contracts/seams.txt`.
- **Play-time fallback:** `internal/api/handlers/bloem_playback_fallback.go`, called from the
  hooks in `playback_v3.go`.
- **Background jobs:** `fallbackroots.SkipsBackgroundReads` and `SkipsBackgroundReadsSQL`
  (`internal/fallbackroots/background.go`), called from hooks in `internal/trickplay`,
  `internal/chapterthumbs` and `internal/scanner` (`bloem_fallback_probe.go`); the next episode's
  prefetch file goes through `catalog.HideFallbackVersions` (`internal/keptsub/bloem_fallback.go`).
  The marker analyzer lists its candidates through `intromarkers.SkipFallbackCopies`, which
  `cmd/silo/main.go` applies when it builds the analyzer.
- **Scans:** `fallbackroots.Reachable` and `Lookup` (`internal/fallbackroots/availability.go`),
  called from hooks in the scanner's root probes, walk and file `stat`
  (`internal/scanner/bloem_fallback_scan.go`). A mirrored copy: `fallbackroots.MirrorOf` and
  `fallbackroots.MirrorOfLogicalPath` (`internal/fallbackroots/mirror.go`), called from
  `processFile` (`internal/scanner/bloem_fallback_mirror.go`: `bloemScanMirroredCopy` and
  `bloemRescanMirroredCopy`) for filesystem roots and from `Scanner.MirrorStorageVideo` during
  native storage scans (`internal/libraryingest/storage_scan.go`). Both share the same guards:
  same library, not an extra, a complete probe, and a size within 1%.
- **Native fallback tracking:** `bloem_fallback_storage_locations`
  (`migrations/sql/20261205120000_bloem_fallback_storage_locations.sql`) links active and
  retired native fallback `library_storage_locations` rows to `bloem-storage:<location_id>/`
  prefixes (`storagesource.ScopedCatalogLocation`). `resourcetenancy` propagates
  `FallbackScoped` in `nativeAggregateLocations` (`bloem_storage_management.go` /
  `storage_scan.go`), and `nativestorage/library_mutations.go` preserves active fallback
  locations during admin UI library edits.
- **Endpoint and support bundle:** `internal/api/handlers/bloem_storage_status.go`
  (`GET /api/bloem/v2/admin/platform/storage/status`),
  `internal/api/handlers/bloem_support_bundle.go` (`HandleBloemSupportBundle`,
  `BloemSupportBundle`, `BloemSupportRuntime` at
  `GET /api/bloem/v2/admin/platform/storage/support-bundle`),
  `web/src/components/admin/plugins/StorageHealthCard.tsx`, and the same status as Prometheus
  gauges in `internal/api/handlers/bloem_storage_metrics.go` (see [Monitoring](#monitoring)).
