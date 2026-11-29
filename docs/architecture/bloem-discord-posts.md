# How Bloem's Discord channel posts look

> **Provenance and status.** Added 2026-11-29 because Silo's Discord posts for new episodes and
> movies carried little artwork. Silo's post stays the base; Bloem adds to it on its own lines
> (`internal/notifications/bloem_discord_rich.go`). Live from the first deploy after this change.

An administrator can connect a Discord channel to the server through a webhook. The server then
posts there whenever new movies or episodes become available. Silo's post shows a title, a short
summary, the rating, the genres and a small poster. Bloem makes the post richer, so it looks like
a proper announcement in the channel.

## What a post shows

1. **The title's logo** in the top corner, when the title has one. Otherwise Silo's poster stays.
2. **A large image** across the post: the episode's own still when a single new episode arrived,
   otherwise the title's backdrop.
3. **The episode itself**, for a single new episode: its title, when it aired and its own
   synopsis. Placeholder text such as "TBA" is left out.
4. **Runtime** and **library**, next to Silo's rating and genres.
5. **A link** that opens the title in the web app, both on the title and as "▶ Open in Silo".

Several new episodes of one series in the same post keep the series' backdrop and leave out the
episode block. A movie gets its logo, backdrop, runtime, library and link.

## Example

Example Media's channel `#new-additions` gets a post at 21:00: *Dancing With The Stars (NO) —
S21 E19*. The post shows the show's logo, the episode's still, "**Finale** · aired 28 Nov 2026"
with the episode's synopsis, the rating and genres, "Runtime 1 h 35 min", "Library TV Shows -
International", and "▶ Open in Silo". Members click the link and land on the show's page.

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
| Rich content | Bloem's extra data for a group (`bloemRichContent`): logo, large image, episode details, runtime, library, watch link. |
| Art resolver | What turns stored artwork into a link the post may carry (`bloemDiscordArtURL`, which mirrors Silo's `discordPosterURL`). |

## For developers

- `bloem_discord_rich.go` holds everything: the loader (`bloemLoadRichContent`, three batch queries
  on `media_items`, `episodes` and `media_folders` in the sweep's transaction), the art resolver on
  `System`, and `applyBloemRichEmbed`.
- Hooks in Silo files, each one line and labelled `// Bloem:`, declared in `contracts/seams.txt`:
  - `server_channel_payload.go`: `ContentMeta.Bloem`, and `applyBloemRichEmbed(&embed, group)`
    after Silo sets the poster thumbnail.
  - `server_channel_worker.go`: the worker's `bloemArt` field and the call to
    `bloemEnrichContentGroups` for Discord channels.
  - `webhook_payload_discord.go`: the embed's `Image` field.
  - `system.go`: `serverChannelSweep.bloemArt = system`.
- A failed query is logged and the plain Silo post goes out. A richer post never blocks the plain
  one, and generic webhooks never get Bloem's data.
- Silo's message budget (`fitDiscordMessage`, 6,000 characters over at most 10 embeds) still
  applies after Bloem's fields are added.
- Tests: `bloem_discord_rich_test.go` (with and without the extra data, placeholder text, runtime
  labels).
