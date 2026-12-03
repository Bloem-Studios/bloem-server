# Storage trouble and fallback copies

A library's files can sit on storage that fails: a network mount that hangs, a disk that
returns errors, a mount that is gone and leaves an empty folder. This page says what the server
does about it, and how a second copy of the media can keep playing while the first is down.

The server does not assume a storage system. It sees folders and files, and what happens when
it reads them.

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
   one answers, the server clears it and queues a rescan of that folder.

## How a folder gets marked

A library folder (root) goes into trouble when a real request shows it failing:

- the playback check of a file times out (3 seconds), or fails with `EIO`, `ENOTCONN`,
  `ESTALE`, `ETIMEDOUT` or `EHOSTDOWN`;
- a file is not found, and a one-time background check of its folder finds the folder
  unreachable, or empty (the sign of a lost mount). A not-found answer alone marks nothing,
  because one deleted file is not an outage. The file is marked missing as before.

A single file goes into trouble only on evidence that its data won't read. Two kinds of report
count, and each must be confirmed first:

- A player's failure report (a replan) counts only when it says the stream stopped arriving:
  `browser_engine_read_failed`, `browser_engine_startup_timeout` or `startup_timeout`. Codec,
  transport and plan failures are routine on healthy files and never count.
- A transcode segment that timed out counts only when the encoder made no progress at all
  during the wait. An encoder that is restarting, or that is a new generation still starting
  up, does not count.

Each playback session counts once per file. A client that retries, or walks down its fallback
ladder, cannot reach the threshold alone.

Every reported failure is then checked by a quick read of that file (64 KiB), off the request
path. If the storage returns an error, the failure counts at once. If the read is still
blocked after 15 seconds, it counts as hung. At most 8 such reads run at once. When all 8 are
busy, a read already hung on the same storage folder vouches for other files on that folder.
Otherwise the report is dropped, and a warning is logged.

When 2 confirmed failures from different sessions land within 2 minutes, the file is in
trouble for 10 minutes, and its entry expires on its own. The next play uses the fallback copy.
A confirmed failure also checks the file's folder in the background, and marks it only if that
check fails.

An empty folder does not count as recovered. It stays in trouble until it has files again.

## Fallback roots

The server setting `bloem.fallback_roots` is a JSON array:

```json
[{"library_id": 2, "path": "/mnt/copies/movies"}]
```

Each path must be absolute, no root may contain another, and the library must exist. The
server registers each root as a path of its library, so the scanner catalogs the files, and it
removes only the paths it added. A root taken out of the setting is retired: it stays hidden
until the library has no files under it. Every node follows the database, so all nodes agree.
A fallback copy has to be matched to the same episode or movie by the normal scan.

Where the copies come from is up to the operator. They can be links into another storage
system, or a plain copy. The server only needs the files.

## Hiding

While an item's main copy is present, readable by the viewer, and not in trouble, its fallback
copy is invisible. It is not a version, default, edition, download choice, quality or bandwidth
alternate, play target or new arrival. Counts, badges and `MediaSourceCount` leave it out too.
The viewer's quality cap never lets a hidden copy through.

When the item has no healthy main copy, the fallback copy shows as its ordinary version. A main
copy in trouble is then hidden in its turn, so the item shows one version, the copy, until the
trouble clears and the main copy hides the copy again. When the copy is in trouble too, missing,
or out of the viewer's reach, the main copy stays: an item never loses its last version.

## Playing the copy

When a playback start or replan names a file that is missing or in trouble, the server plays the
item's fallback copy in its place. This holds for a file already marked missing too, so a start
from a remembered file (continue watching, a link) plays the copy. Audio and subtitle choices move with it, and the viewer's
access checks still apply. A seek during an outage moves to the copy at the same position. A
copy is never saved as the viewer's preferred version.

With no copy, a start answers `503 source_unavailable` and a replan answers
`dependency_unavailable`, so the client tries again.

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
Without a running tracker it answers healthy with empty lists.

## Switching storage

When an administrator switches a library from one Silo to another with prepare, prepare
withdraws the fallback roots, so a copy is not left catalogued under a library that is moving.
This is handled by a separate change that lands alongside this one.

## Known gaps

- A disk that lists its folders but won't read file data raises no folder alarm. Such a failure
  is caught only through per-file signals. It takes two sessions whose failures are confirmed
  by a read check (see above). Until then each file's first failures still show the viewer an
  error.
- The tracker lives in memory. A restart forgets what it learned and learns it again from the
  next failures.
- Trouble is found by playing. A file nobody plays is not checked.

## For developers

- **Trouble tracker:** `internal/storagetrouble` (`Default()`, `Snapshot()`, `TroubledFiles()`).
  `cmd/silo/bloem_storage_trouble.go` installs it, resolves a failing file to its folder, and
  queues the recovery rescan (`storage_recovered`, subtree mode).
- **Preflight:** `internal/api/handlers/bloem_storage_preflight.go`; see
  `bloem-silo-fixes-pending-upstream.md`.
- **Fallback roots:** `internal/fallbackroots` (registry, sync, watcher, library-edit guard).
  Hiding is `catalog.HideFallbackVersions(For)` in Go and one condition in
  `mediaFileAccessConditions` for SQL. Silo files carry one-line hooks, declared in
  `contracts/seams.txt`.
- **Play-time fallback:** `internal/api/handlers/bloem_playback_fallback.go`, called from the
  hooks in `playback_v3.go`.
- **Endpoint:** `internal/api/handlers/bloem_storage_status.go`.
