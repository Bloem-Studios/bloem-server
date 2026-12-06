# How Live TV works

Silo has no Live TV and lists it as a non-goal; Bloem maintains it (see [BLOEM_AGENTS.md](../../BLOEM_AGENTS.md)).
The tuner, guide and recording code is an attributed adaptation of Prairie Server, and Xtream providers are Bloem's
own addition. This page explains Live TV in plain language. The technical pages linked at the end hold the invariants.

Live TV lets viewers watch channels as they are broadcast, follow a programme
guide and record programmes. This page covers where the channels come from, what
happens when someone tunes in, and how a recording becomes something you can
play later.

## Where the channels come from

![Three kinds of source feed channels into Bloem, which adds a guide and a recorder; Bloem's apps show Live TV, other apps do not](images/live-tv/sources.svg)

A platform administrator connects one or more **sources**:

- **A tuner on your network.** A SiliconDust HDHomeRun box connected to an
  antenna or cable. Bloem can find it on the local network, or you give it the
  tuner's address.
- **Dispatcharr.** A program that makes IPTV sources look like an HDHomeRun
  tuner, so Bloem treats it as one.
- **An Xtream provider.** A paid IPTV service on the internet. Bloem takes only
  its live channels, never its films or series, and keeps its password encrypted
  with the server's secret key.

Bloem turns each source into a list of **channels** and adds a **programme
guide**. The guide comes from Schedules Direct, an XML lineup, or the Xtream
provider's own guide. Up to three guides can be switched on at once.

Live TV is only in the web app and Bloem's own apps. Silo's apps, Jellyfin apps
and Audiobookshelf apps do not get it: they don't know Bloem's Live TV, and
Bloem does not offer it to them. Bloem only plays channels from a source an
administrator set up. It never plays a web address someone pastes in.

## What happens when someone tunes in

![Four checks before a channel plays, each with its refusal](images/live-tv/tune-in.svg)

1. **Who is watching?** The app has signed in and picked a profile in an active
   organization, as for any video.
2. **May this viewer watch Live TV?** This is a separate permission. Ordinary
   accounts don't have it until an administrator turns it on for the account; a
   group or plan can still forbid it. An admin account's main profile always has
   it. Without it, the app shows no Live TV at all.
3. **May this viewer play video?** The plan must allow playback. A browse-only
   plan or a storefront preview visitor never plays Live TV, even with the
   permission.
4. **Is a connection free?** Each tuner or provider carries a set number of
   streams at once. For an Xtream provider that number is one unless the
   administrator chose more, up to 64, and never more than the provider allows.
   Watching and recording share these connections, across every Bloem server.

While the channel plays, the app checks in every 30 seconds to keep its
connection. Leaving the channel frees the connection for someone else. Bloem
checks both permissions again as it sends the video.

For unprobed Xtream and IPTV streams, Bloem plans a copy-first HLS stream when
the viewer's device can decode H.264 video and stereo AAC audio, avoiding
unnecessary software conversion while still honouring client or administrator
resolution caps and transcode policy.

While watching in the web player, a localized **zapping overlay** shows the
channel number and name, what is on now with a progress bar, what is on next,
and **Previous** / **Next** channel controls. Keyboard shortcuts (`ArrowUp` or
`PageUp` for the next enabled channel, `ArrowDown` or `PageDown` for the
previous one) switch channels smoothly without leaving the player.

## How a recording works

![Three ways to ask for a recording lead to the recorder, a file, and a library scan](images/live-tv/recording.svg)

Viewers with the Live TV permission ask for a recording in one of three ways:
from the guide, by channel and time, or with a **recording rule**. A rule
records every programme whose title matches, optionally on one channel or only
new episodes, or one series from the guide.

At the time, Bloem records the programme using one of the source's connections
and writes a file to the recordings folder on the server's disk. **The recording
does not appear in the catalog by itself.** An administrator adds the recordings
folder to a library and scans it; then the recording plays like any other video.

Viewers with multiple recording rules can search them by title, series or
channel on the **Recording rules** tab. Platform administrators can filter the
**Recordings** list by status (scheduled, recording, completed or failed) and
search by title, status or error text.

Good to know:

- Removing a recording rule doesn't cancel recordings it already scheduled, and
  deletes no files.
- Removing an Xtream provider deletes its channels, guide and scheduled
  recordings, but never recorded files.
- Bloem doesn't delete old recordings for you yet. A rule's "keep the last N"
  setting is stored but not applied.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Sources, channels, guides and transcoding settings, under **Manage → Live TV** in the Platform context, with the main profile selected and any PIN entered. Who has the Live TV permission. |
| Viewer with the Live TV permission | Watching, and their own recordings and recording rules. |
| An admin account's main profile | Other viewers' Live TV sessions and recordings. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Live TV | `internal/livetv`, served under `/api/bloem/v2/livetv` |
| Live TV permission | `watch_live_tv` (`internal/permissioncatalog`) |
| Source, tuner | a tuner row; an Xtream provider is a tuner of type `xtream` |
| Connections | the tuner's connection budget; Xtream uses durable connection leases |
| Programme guide | guide sources (EPG); an Xtream guide is a source of type `xtream` |
| Zapping overlay | in-player Now & Next EPG HUD and channel switching (`web/src/pages/LiveTVWatch.tsx`, `web/src/components/livetv/LiveTVPlayer.tsx`) |
| Recording, recording rule | DVR entries and DVR rules |

## For developers

- **API:** [Live TV](../bloem/api/live-tv.md): every route under
  `/api/bloem/v2/livetv`, with its credentials, fields and error codes.

### Stream planning, guide scaling and player controls

- **Copy-first IPTV stream planning:** `PlanLiveStream`
  (`internal/livetv/stream_plan.go`, called from `internal/livetv/service.go`)
  uses `BroadcastSourceCodecs` (`mpeg2video` / `ac3` 5.1) for broadcast tuners
  and `IPTVSourceCodecs` (`h264` / `aac` stereo) for unprobed Xtream/IPTV
  streams. When a client reports codec capabilities that include H.264 and AAC
  and requests no downscale, the HLS bridge remuxes copy-first instead of
  forcing a software video transcode. Operator policy
  (`TranscodeSettings.applyTo` in `internal/livetv/transcode_settings.go`) still
  applies `PlayMethod` (`auto`, `copy`, `transcode`), `MaxResolution` downscale
  caps, frame-rate caps and `MaxTranscodes` concurrency limits.
- **Guide query scaling:** `useLiveTVGuide` (`web/src/hooks/queries/useLiveTV.ts`,
  `MAX_GUIDE_CHANNEL_QUERY_IDS = 100`) and `web/src/pages/LiveTV.tsx` omit
  `?channels=` when requesting all enabled channels or more than 100 channel
  IDs so large IPTV lineups never trigger `414 URI Too Long`. On the server,
  `PgStore.ListGuide` (`internal/livetv/store.go`) scopes an omitted `channels`
  filter to enabled channels (`livetv_channels.enabled`).
- **In-player Zapping HUD:** `LiveTVWatch` (`web/src/pages/LiveTVWatch.tsx`)
  and `LiveTVPlayer` (`web/src/components/livetv/LiveTVPlayer.tsx`) render a
  localized Now & Next overlay with programme progress bar, Prev/Next channel
  buttons and `ArrowUp`/`PageUp` (next) and `ArrowDown`/`PageDown` (previous)
  keyboard shortcuts that cycle enabled channels and ignore events originating
  from editable inputs.
- **DVR filtering and rule search:** `RecordingsTab` in
  `web/src/pages/AdminLiveTV.tsx` provides counted status filter pills
  (`all`, `scheduled`, `recording`, `completed`, `failed`) and inline search
  when more than one recording exists. `LiveTVSeriesRules`
  (`web/src/components/livetv/LiveTVSeriesRules.tsx`) provides inline search by
  title, `series_id` or channel label when more than one rule exists.
- **EPG full-text search, category filters and quick filters:**
  `GET /api/bloem/v2/livetv/guide/search` (`PgStore.SearchGuide` in
  `internal/livetv/store.go`, `LiveTVHandler.HandleSearchGuide` in
  `internal/api/handlers/livetv.go`) matches `title`, `subtitle`, `description`
  and `genres` across enabled channels (`limit` default 50, max 200). The web
  Guide tab (`web/src/pages/LiveTV.tsx`, `LiveTVGuideGrid.tsx`) adds debounced
  EPG search with 1-click **Watch** / **Record** actions, counted channel
  category filter pills (`group_title` / `category`) and quick-filter pills
  (**All**, **On now**, **New**, **Live**, **Movies**).
- **Channel health telemetry and admin connectivity probe:**
  `ChannelHealthTracker` (`internal/livetv/channel_health.go`, bounded 4,096
  entries) records tune success and failure in memory without DB writes.
  `GET /api/bloem/v2/livetv/admin/channels/health` reports `unknown`,
  `healthy`, `degraded` or `offline` status and latency;
  `POST /api/bloem/v2/livetv/admin/channels/{id}/test` runs a bounded 8-second
  SSRF-safe upstream probe (sanitizing credentials) surfaced as live badges and
  a 1-click **Test** control in `web/src/pages/AdminLiveTV.tsx`.
- **DVR tuner-slot conflict detection:** `Service.DetectRecordingConflicts`
  (`internal/livetv/recorder.go`) runs sweep-line overlap counting against the
  tuner or Xtream provider slot limit. `GET /api/bloem/v2/livetv/recordings/conflicts`
  lets `ManualRecordingForm.tsx` warn before scheduling, and
  `POST /api/bloem/v2/livetv/recordings` includes an additive optional
  `conflict_warning` object while keeping `201 Created` scheduling intact.

Technical pages, each with pictures of its own:

- [How apps reach Live TV](live-tv-client-access.md): the two permissions, capability
  discovery, how apps tune in and let go, and the routes' error codes.
- [How Xtream Live TV providers work](xtream-live-tv.md): encrypted provider accounts,
  the four fixed requests, shared connection leases and guide limits.
- [How Live TV finds tuners](../livetv-tuner-discovery.md): finding HDHomeRun and
  Dispatcharr tuners, and discovery from Docker.
- [Media ownership across API replicas](bloem-cluster-media.md): which server owns
  a Live TV session.
- [Admin guide, Live TV](../wiki/admin-guide.md#210-live-tv): setting it up.

The pictures are SVG files under `images/live-tv/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
