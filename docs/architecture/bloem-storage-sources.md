# How storage sources work

Silo's libraries read files from paths on the server. Bloem adds **native
storage**: libraries that also read from S3 buckets, the Bookwarehouse book
service, and Infinidysk Usenet streaming servers, through approved storage
plugins. It is experimental. The technical pages and the API are linked in the
[For developers](#for-developers) section.

This page covers where a library's files can live, how a bucket becomes titles on
the screen, and who can change what. What happens during a scan, and how stored
titles play, is on the [native storage page](bloem-native-storage.md).

## Where a library's files can live

![Folders, S3 buckets, Bookwarehouse and Infinidysk feed one library of ebooks, movies, series or audiobooks](images/storage/where-files-live.svg)

A library can read its files from four kinds of place, mixed as needed:

- **A folder on the server**, as in Silo: a path on the server's disk or a
  mounted share.
- **An S3 bucket**, at Backblaze B2, Wasabi, Cloudflare R2, Amazon S3,
  DigitalOcean Spaces, Hetzner or another S3 service. One **source** can cover a
  single bucket, or every bucket its keys can see.
- **Bookwarehouse**, a book service whose shelves Bloem browses like folders.
- **[Infinidysk 2.x](https://www.infinidysk.com/v2/)** ([GitHub](https://github.com/infinidysk/infinidysk), plugin `bloem.storage.infinidysk`), a Usenet streaming server read
  directly over HTTP `Range` requests with no rclone or FUSE mount. It supports
  direct API browsing (`/content`) or local symlink trees (such as Sonarr,
  Radarr, or fallback harvester trees) and can run in any of three topologies:
  1. **Standalone (zero local media storage mounts):** attach the
     Infinidysk source as the only location of a `movies` or `series` library
     (no filesystem paths at all; note that background jobs such as trickplay,
     chapter thumbnails, and intro/credits detection read from Infinidysk on
     primary libraries unless disabled, and stock Silo does not serve
     `bloem-storage:` locations).
  2. **Hybrid:** mix local storage folders and an Infinidysk source
     side-by-side in the same library.
  3. **Hidden fallback:** keep primary local storage folders visible and attach
     Infinidysk via [native fallback roots](bloem-storage-fallback.md#fallback-roots)
     (`bloem.fallback_roots`, where background reads are skipped and mirrored
     copies catalog with zero remote bytes read).

S3, Bookwarehouse and Infinidysk are read through a **storage plugin**: a small
program Bloem trusts only when its release matches an approved checksum. Bloem
never mounts the storage as a folder. It asks the plugin for a list of files and
for the bytes it needs, when it needs them.

An S3 source can hold **ebooks**, **movies**, **series (TV)** and **audiobooks**
(series need S3 storage 0.4.6 or later; earlier releases leave series out);
Bookwarehouse holds ebooks, audiobooks, **manga** and **comics** (a comics
library is a manga library named Comics); Infinidysk holds **movies** and
**series (TV)**. Stored movies and TV episodes can be played and downloaded through Bloem and
Jellyfin apps; stored audio is served in Bloem apps and the web app (not yet
through Audiobookshelf apps).

It is **experimental**: it works, but no storage service is certified yet. A
source keeps its settings when its plugin is removed, and its keys are stored
encrypted and never shown again.

## From a bucket to the screen

![Five steps: add a source, choose folders, give them to a library, scan, watch](images/storage/add-a-source.svg)

1. **Add a source.** Choose the service and its region and enter the access
   keys. Bloem works out the address from the service and region.
2. **Choose folders.** Browse the buckets and folders. Pick one or several, or
   the whole source, including buckets created later.
3. **Give them to a library.** A new library, or another location for an
   existing one, beside its ordinary folders.
4. **Scan.** Bloem lists the files and reads their names the way Silo reads
   folders, so `13 Eerie (2013)/film.mkv` becomes "13 Eerie" (2013). It skips
   samples and extras and reads only what it needs.
5. **Watch, read, listen.** The titles appear with their covers for everyone the
   library is open to.

Good to know:

- Keys can be replaced later without touching the libraries.
- Testing a source reports whether the connection succeeded alongside its
  round-trip latency in milliseconds (`ms`).
- When more than one source is configured, the **Storage sources** panel offers
  counted status pills (**All**, **Live**, **Needs setup**, **Off**) and a
  search box matching source name, bucket, endpoint, plugin ID and attached
  libraries. In the Platform context, the panel also shows a **Storage &
  fallback health** card with a **Download support bundle** button for a
  redacted diagnostic JSON snapshot.
- An organization's administrator can add sources only for their own
  organization, and only at public internet addresses on a short list of ports.
- If one source fails during a scan, the library's other folders and sources are
  still scanned. The library's "last scanned" time moves on only when every part
  succeeded. A failed scan of a source tries again by itself, up to five times,
  picking up where it stopped.
- A file the source no longer lists is marked missing after a second complete
  scan also leaves it out; one the source reports as removed is marked missing at
  once. See [when a file disappears](bloem-native-storage.md#when-a-file-disappears).

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Storage plugins (including S3 and Infinidysk catalog install/upgrade and local symlink-tree settings), platform sources, fallback roots, every library location. |
| Organization administrator | Sources and library locations owned by their own organization, at public internet addresses only. S3 and Infinidysk catalog installs/upgrades and local path settings stay with the platform. |
| Viewers | Nothing here; they see the titles like any others. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Storage plugin | a native storage installation (`bloem_storage_installations`) serving `bloem.plugin.v1.StorageProvider` |
| Source | `bloem_storage_sources`, with encrypted configuration and a revision |
| A library's folders on a source | `library_storage_locations` and `bloem_storage_selected_roots` |
| A file from a source | `bloem_storage_file_refs`; its catalog path starts with `bloem-storage:` and is never a real path |
| What a source can hold | `supported_source_media` in the native-storage capability document |
| Lease pre-warming | `LeasePrewarmer` (`internal/nativestorage/prewarm.go`) |
| Health card & support bundle | `StorageHealthCard.tsx`, `GET /api/bloem/v2/admin/platform/storage/support-bundle` |

## For developers

- **API:** [storage sources](../bloem/api/storage.md): plugins, sources,
  credential rotation, bucket and folder browsing and library locations, in the
  platform scope and in an organization's scope.
- **Lease pre-warming (`internal/nativestorage/prewarm.go`):** `LeasePrewarmer`
  performs best-effort, non-blocking asynchronous open+close warming of
  native-storage file leases and remote metadata/headers. Defaults bound
  concurrency to 2 (`DefaultPrewarmMaxConcurrency`), enforce a 5-minute
  per-`(fileID, location)` cooldown (`DefaultPrewarmCooldown`, pruning expired
  keys above `maxPrewarmTrackedKeys = 4096`), and cap each open at 5 seconds
  (`DefaultPrewarmTimeout`). When all slots are busy or a key is within its
  cooldown window, `Prewarm` skips immediately without blocking callers.
  `Coordinator.OpenForPrewarm` and `PlaybackPrewarmOpener` adapt ebook and
  playback authority openers to `PrewarmOpener`.
- **Platform health card, support bundle and panel controls:**
  - `StorageHealthCard` (`web/src/components/admin/plugins/StorageHealthCard.tsx`)
    renders inside `StorageSourcesPanel` in the Platform context, polling
    `GET /api/bloem/v2/admin/platform/storage/status` and downloading a
    redacted diagnostic bundle from
    `GET /api/bloem/v2/admin/platform/storage/support-bundle`
    (`?download=1` / `?download=true` sets `Content-Disposition: attachment; filename="bloem-support-bundle.json"`).
  - `StorageSourcesPanel` (`web/src/components/admin/plugins/StorageSourcesPanel.tsx`)
    adds counted status filter pills (`all`, `live`, `setup`, `off`) and search
    across source name, bucket, endpoint, provider source ID, plugin ID and
    attached library names when more than one active source exists.
  - `StorageSourceRow` (`web/src/components/admin/plugins/StorageSourceRow.tsx`)
    measures and displays connection test round-trip latency (`ms`) beside the
    test verdict.
- [How native storage works](bloem-native-storage.md): the model, scanning,
  covers, reading, the plugin protocol and operations, including the
  organization-scope address guard, bucket browsing limits and the
  `BLOEM_NATIVE_STORAGE_APPROVALS` file that pins S3 and Infinidysk releases.
- [Storage trouble and fallback copies](bloem-storage-fallback.md): mixing
  primary filesystem folders with native storage fallback roots (including
  zero-read mirrored Infinidysk copies).
- [How stored movies play](bloem-native-video-playback.md) and
  [how stored audiobooks play](bloem-native-audio-playback.md).
- [How a scan reads a stored file](bloem-native-scan-reader.md),
  [how a trusted tool reads a stored file](bloem-native-tool-input.md) and
  [how Bloem looks inside a stored file](bloem-native-probe.md).
- [S3 storage notes](../bloem/overlays/s3-storage-setup.md): S3 for Silo's Assets
  store, which is separate from storage sources.

The pictures are SVG files under `images/storage/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
