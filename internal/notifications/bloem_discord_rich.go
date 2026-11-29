package notifications

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Bloem's richer Discord posts for server channels. Silo's content embed shows a
// title, a short overview, rating and genre fields and a poster thumbnail. Bloem
// turns it into a compact post, on its own lines:
//
//   - the title's logo as the thumbnail (the poster stays the fallback),
//   - a large image: the episode's still for a single new episode, otherwise the
//     title's backdrop,
//   - one synopsis: a single episode's own, otherwise the title's,
//   - a real episode title after the episode number (not "Episode 2347"),
//   - no fields: one line of facts (author, rating, genres, runtime) and one line
//     of links led by "Open in Silo", with the library in the footer.
//
// Images follow the admin's poster mode exactly as Silo's poster does
// (System.bloemDiscordArtURL mirrors System.discordPosterURL): public provider
// artwork by default, presigned server-storage URLs only under the "server"
// opt-in, nothing when posters are off. The watch link uses the same public
// base as email links and is left out when none is configured.

// bloemRichContent is the extra display data Bloem loads for one content group.
type bloemRichContent struct {
	LogoURL         string
	ImageURL        string
	EpisodeTitle    string
	EpisodeOverview string
	RuntimeMinutes  int
	LibraryName     string
	WatchURL        string
}

// bloemRichArt resolves Bloem's extra artwork and the web link base. System
// implements it; nil leaves Silo's embed as it is.
type bloemRichArt interface {
	bloemDiscordArtURL(ctx context.Context, path, sourcePath, imageType string) string
	bloemWebBase(ctx context.Context) string
}

// bloemDiscordArtURL resolves any artwork kind for a Discord embed under the
// admin's poster mode, the same decision discordPosterURL makes for posters.
func (s *System) bloemDiscordArtURL(ctx context.Context, path, sourcePath, imageType string) string {
	mode := s.Settings.DiscordPosterMode(ctx)
	if mode == DiscordPostersOff {
		return ""
	}
	if u := embedPosterURL(path, sourcePath); u != "" {
		return u
	}
	if mode != DiscordPostersServer || s.images == nil || path == "" {
		return ""
	}
	return s.absoluteArtworkURL(ctx, s.images.PresignImageURL(ctx, path, imageType, ""))
}

// bloemWebBase is the public origin of the web app, or "" when unknown.
func (s *System) bloemWebBase(ctx context.Context) string {
	return strings.TrimRight(s.emailLinkBase(ctx), "/")
}

// bloemEnrichContentGroups loads the extra data for each group. A failed query
// is logged and leaves the groups as Silo built them: a richer post must never
// block the plain one.
func (w *serverChannelWorker) bloemEnrichContentGroups(ctx context.Context, tx pgx.Tx, groups []ContentGroup) {
	if w.bloemArt == nil || len(groups) == 0 {
		return
	}
	if err := bloemLoadRichContent(ctx, tx, w.bloemArt, groups); err != nil {
		w.logger.WarnContext(ctx, "server channel rich embed data unavailable; posting the plain embed",
			"component", "notifications", "error", err)
	}
}

func bloemLoadRichContent(ctx context.Context, tx pgx.Tx, art bloemRichArt, groups []ContentGroup) error {
	itemIDs := make([]string, 0, len(groups))
	episodeIDs := make([]string, 0, len(groups))
	libraryIDs := make([]int, 0, len(groups))
	for _, g := range groups {
		if id := bloemGroupContentID(g); id != "" {
			itemIDs = append(itemIDs, id)
		}
		if len(g.Episodes) == 1 && g.Episodes[0].EpisodeID != "" {
			episodeIDs = append(episodeIDs, g.Episodes[0].EpisodeID)
		}
		libraryIDs = append(libraryIDs, g.LibraryID)
	}
	items, err := bloemLoadTitleArt(ctx, tx, itemIDs)
	if err != nil {
		return err
	}
	episodes, err := bloemLoadEpisodes(ctx, tx, episodeIDs)
	if err != nil {
		return err
	}
	libraries, err := bloemLoadLibraryNames(ctx, tx, libraryIDs)
	if err != nil {
		return err
	}
	base := art.bloemWebBase(ctx)
	for i := range groups {
		g := &groups[i]
		id := bloemGroupContentID(*g)
		a := items[id]
		rich := bloemRichContent{
			LogoURL:        art.bloemDiscordArtURL(ctx, a.logo, a.logoSrc, "logo"),
			ImageURL:       art.bloemDiscordArtURL(ctx, a.backdrop, a.backdropSrc, "backdrop"),
			RuntimeMinutes: a.runtime,
			LibraryName:    libraries[g.LibraryID],
		}
		if len(g.Episodes) == 1 {
			if e, ok := episodes[g.Episodes[0].EpisodeID]; ok {
				bloemApplyEpisode(ctx, art, &rich, e)
			}
		}
		if base != "" && id != "" {
			rich.WatchURL = base + "/item/" + url.PathEscape(id)
		}
		g.Meta.Bloem = rich
	}
	return nil
}

type bloemTitleArt struct {
	logo, logoSrc, backdrop, backdropSrc string
	runtime                              int
}

type bloemEpisodeInfo struct {
	title, overview, still, stillSrc string
	runtime                          int
}

func bloemLoadTitleArt(ctx context.Context, tx pgx.Tx, ids []string) (map[string]bloemTitleArt, error) {
	out := map[string]bloemTitleArt{}
	rows, err := tx.Query(ctx, `
		SELECT content_id, COALESCE(logo_path, ''), COALESCE(logo_source_path, ''),
		       COALESCE(backdrop_path, ''), COALESCE(backdrop_source_path, ''), COALESCE(runtime, 0)
		FROM media_items WHERE content_id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load title artwork: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var a bloemTitleArt
		if err := rows.Scan(&id, &a.logo, &a.logoSrc, &a.backdrop, &a.backdropSrc, &a.runtime); err != nil {
			return nil, fmt.Errorf("scan title artwork: %w", err)
		}
		out[id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load title artwork: %w", err)
	}
	return out, nil
}

func bloemLoadEpisodes(ctx context.Context, tx pgx.Tx, ids []string) (map[string]bloemEpisodeInfo, error) {
	out := map[string]bloemEpisodeInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT content_id, COALESCE(title, ''), COALESCE(overview, ''),
		       COALESCE(still_path, ''), COALESCE(still_source_path, ''), COALESCE(runtime, 0)
		FROM episodes WHERE content_id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load episode details: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var e bloemEpisodeInfo
		if err := rows.Scan(&id, &e.title, &e.overview, &e.still, &e.stillSrc, &e.runtime); err != nil {
			return nil, fmt.Errorf("scan episode details: %w", err)
		}
		out[id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load episode details: %w", err)
	}
	return out, nil
}

func bloemLoadLibraryNames(ctx context.Context, tx pgx.Tx, ids []int) (map[int]string, error) {
	out := map[int]string{}
	rows, err := tx.Query(ctx, `SELECT id, name FROM media_folders WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load library names: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("scan library names: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load library names: %w", err)
	}
	return out, nil
}

// bloemApplyEpisode puts a single new episode's own details on the post: its
// title and synopsis, its runtime, and its still as the large image. The air
// date stays out: daily shows often arrive before their broadcast.
func bloemApplyEpisode(ctx context.Context, art bloemRichArt, rich *bloemRichContent, e bloemEpisodeInfo) {
	rich.EpisodeOverview = bloemRealText(e.overview)
	if !bloemNumberedEpisodeTitle.MatchString(strings.TrimSpace(e.title)) {
		rich.EpisodeTitle = bloemRealText(e.title)
	}
	if e.runtime > 0 {
		rich.RuntimeMinutes = e.runtime
	}
	if still := art.bloemDiscordArtURL(ctx, e.still, e.stillSrc, "still"); still != "" {
		rich.ImageURL = still
	}
}

// bloemGroupContentID is the media item a group's post is about: the flat item,
// or the series of an episode group.
func bloemGroupContentID(g ContentGroup) string {
	if g.ItemID != "" {
		return g.ItemID
	}
	return g.SeriesID
}

// bloemNumberedEpisodeTitle matches titles that only repeat a number, such as
// "Episode 12" or a daily show's "Épisode 2347"; the post already names the
// season and episode.
var bloemNumberedEpisodeTitle = regexp.MustCompile(`(?i)^(episode|épisode|episodio|episódio|folge|odcinek|avsnitt|jakso)?\s*#?\d+$`)

// applyBloemRichEntry turns the digest entry Silo built into Bloem's compact
// post. Without Bloem's data (posters off, a failed load, generic webhooks
// never reach here) Silo's entry stays exactly as built.
func applyBloemRichEntry(entry *discordDigestEntry, group ContentGroup) {
	rich := group.Meta.Bloem
	if rich == (bloemRichContent{}) {
		return
	}
	embed := &entry.embed
	if rich.LogoURL != "" {
		embed.Thumbnail = &discordEmbedMedia{URL: rich.LogoURL}
	}
	if rich.ImageURL != "" {
		embed.Image = &discordEmbedMedia{URL: rich.ImageURL}
	}
	if rich.WatchURL != "" {
		embed.URL = rich.WatchURL
	}
	if rich.EpisodeTitle != "" {
		embed.Title = truncateWithEllipsis(contentGroupTitle(group)+" · "+rich.EpisodeTitle, discordTitleLimit)
	}
	if rich.EpisodeOverview != "" {
		entry.teaser = overviewSnippet(rich.EpisodeOverview)
	}
	links := entry.links
	if rich.WatchURL != "" {
		links = strings.TrimSuffix("[▶ Open in Silo]("+rich.WatchURL+") • "+links, " • ")
	}
	entry.links = strings.TrimSpace(bloemFactsLine(embed.Fields, rich.RuntimeMinutes) + "\n" + links)
	embed.Fields = nil
	if rich.LibraryName != "" && embed.Footer != nil {
		embed.Footer.Text = truncateWithEllipsis(rich.LibraryName, 64) + " • " + embed.Footer.Text
	}
	embed.Description = joinDescription(entry.teaser, entry.links)
	enforceDiscordTotalLimit(embed)
}

// bloemFactsLine folds Silo's fields (author, rating, genres) and the runtime
// into one line: "★ 5.1 IMDb · Crime, Drama, Thriller · 28 min".
func bloemFactsLine(fields []discordEmbedField, runtimeMinutes int) string {
	parts := make([]string, 0, len(fields)+1)
	for _, f := range fields {
		value := f.Value
		if f.Name == "Author" {
			value = "by " + value
		}
		parts = append(parts, value)
	}
	if runtimeMinutes > 0 {
		parts = append(parts, bloemRuntimeLabel(runtimeMinutes))
	}
	return strings.Join(parts, " · ")
}

// bloemRealText drops metadata placeholders ("TBA", "TBD") that say nothing.
func bloemRealText(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TBA", "TBD", "TO BE ANNOUNCED":
		return ""
	}
	return strings.TrimSpace(s)
}

func bloemRuntimeLabel(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}
