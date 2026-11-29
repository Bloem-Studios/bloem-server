# How Bloem's Discord channel posts look

> **Provenance and status.** Added 2026-11-29 because Silo's Discord posts for new episodes and
> movies carried little artwork. Silo's post stays the base; Bloem adds to it on its own lines
> (`internal/notifications/bloem_discord_rich.go`). Live from the first deploy after this change.

An administrator can connect a Discord channel to the server through a webhook. The server then
posts there whenever new movies or episodes become available. Silo's post shows a title, a short
summary, rating and genre fields and a small poster. Bloem turns it into a compact announcement with
the title's own artwork and no fields.

## What a post shows

1. **The title's logo** in the top corner, when the title has one. Otherwise Silo's poster stays.
2. **The title**, linked to the title's page in the web app. A single new episode adds its own
   title after the episode number, unless that title only repeats a number ("Épisode 2347").
3. **One synopsis**: the episode's own for a single new episode, otherwise the title's.
4. **One line of facts**: author (books), rating, genres and runtime.
5. **One line of links**: "▶ Open in Silo" first, then TMDB, IMDb and TVDB.
6. **A large image** across the post: the episode's still when a single new episode arrived,
   otherwise the title's backdrop.
7. **The library** in the footer, beside Silo's name and the time.

The air date stays out: daily shows often arrive before their broadcast. Several new episodes of
one series in the same post keep the series' synopsis and backdrop.

## Example

Example Media's channel `#new-additions` gets a post at 21:00: *Dancing With The Stars (NO) —
S21 E19 · Finale*. It shows the show's logo, the finale's own synopsis, "★ 4.4 IMDb · Reality ·
1 h 35 min", "▶ Open in Silo • TMDB • TVDB", the episode's still, and "TV Shows - International •
Silo" in the footer. Members click the link and land on the show's page.

## Where the pictures come from

The **Discord posters** setting (`notifications.discord.poster_mode`) decides every image in the
post, the same way Silo decides its poster:

| Setting | Images in the post |
|---|---|
| `off` | none |
| `provider` (Silo's default) | only artwork with a public provider address (TMDB, TVDB). Titles whose artwork the server holds itself get no image. |
| `server` | provider artwork where it exists, otherwise a short-lived signed link to the server's own copy. Discord copies the image when the post goes up. The link names the server's public address. |

The link to the web app uses the server's public address, the same one emails use
(`server.public_url`). Without one, posts have no link.

## Who can change what

| Who | What |
|---|---|
| A server administrator | Connecting channels and choosing what they post (Admin → Notifications), and the Discord posters setting. |
| Nobody, per post | The layout. It follows the rules above. |

## Words used in the code

| Word | Meaning |
|---|---|
| Content group | One post's subject: a movie, or one or more new episodes of a series (`ContentGroup`). |
| Rich content | Bloem's extra data for a group (`bloemRichContent`): logo, large image, episode title and synopsis, runtime, library, watch link. |
| Art resolver | What turns stored artwork into a link the post may carry (`bloemDiscordArtURL`, which mirrors Silo's `discordPosterURL`). |

## For developers

- `bloem_discord_rich.go` holds everything: the loader (`bloemLoadRichContent`, three batch queries
  on `media_items`, `episodes` and `media_folders` in the sweep's transaction), the art resolver on
  `System`, and `applyBloemRichEntry`.
- Hooks in Silo files, each one line and labelled `// Bloem:`, declared in `contracts/seams.txt`:
  - `server_channel_payload.go`: `ContentMeta.Bloem`, and `applyBloemRichEntry` on each digest
    entry right after Silo builds it.
  - `server_channel_worker.go`: the worker's `bloemArt` field and the call to
    `bloemEnrichContentGroups` for Discord channels.
  - `webhook_payload_discord.go`: the embed's `Image` field.
  - `system.go`: `serverChannelSweep.bloemArt = system`.
- A failed query is logged and the plain Silo post goes out. A richer post never blocks the plain
  one, and generic webhooks never get Bloem's data.
- Silo's message budget (`fitDiscordMessage`, 6,000 characters over at most 10 embeds) still
  applies: it shortens the synopsis first and keeps the facts and links lines.
- Tests: `bloem_discord_rich_test.go` (with and without the extra data, numbered and placeholder
  episode titles, runtime labels).
