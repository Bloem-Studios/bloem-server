package notifications

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type bloemTestEmbed struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Thumbnail   *struct {
		URL string `json:"url"`
	} `json:"thumbnail"`
	Image *struct {
		URL string `json:"url"`
	} `json:"image"`
	Footer *struct {
		Text string `json:"text"`
	} `json:"footer"`
	Fields []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"fields"`
}

func bloemDecodeEmbeds(t *testing.T, raw []byte) []bloemTestEmbed {
	t.Helper()
	var body struct {
		Embeds []bloemTestEmbed `json:"embeds"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body.Embeds
}

func bloemEpisodeGroup() ContentGroup {
	return ContentGroup{
		Kind: EventKindEpisode, LibraryID: 30, SeriesID: "series-tvdb-262805",
		Episodes: []ReleaseEvent{{SeriesID: "series-tvdb-262805", EpisodeID: "episode-tvdb-262805-21-19", SeasonNumber: 21, EpisodeNumber: 19}},
		Meta: ContentMeta{Title: "Dancing With The Stars (NO)", Type: "series", PosterURL: "https://image.tmdb.org/t/p/w500/poster.jpg",
			Overview: "Celebrities dance.", Genres: []string{"Reality"}, RatingIMDB: 4.4, TVDBID: "262805"},
	}
}

// A group with Bloem's extras becomes the compact post: logo, large image,
// the episode's own title and synopsis, one facts line, one links line led by
// the watch link, the library in the footer, and no fields.
func TestBloemRichEmbedCompactPost(t *testing.T) {
	g := bloemEpisodeGroup()
	g.Meta.Bloem = bloemRichContent{
		LogoURL: "https://image.tmdb.org/t/p/w500/logo.png", ImageURL: "https://image.tmdb.org/t/p/w500/still.jpg",
		EpisodeTitle: "Finale", EpisodeOverview: "The last dance.",
		RuntimeMinutes: 95, LibraryName: "TV Shows - International", WatchURL: "https://lib.example/item/series-tvdb-262805",
	}
	raw, err := BuildServerChannelDiscordContent([]ContentGroup{g}, false)
	if err != nil {
		t.Fatal(err)
	}
	embeds := bloemDecodeEmbeds(t, raw)
	if len(embeds) != 1 {
		t.Fatalf("embeds = %d, want 1", len(embeds))
	}
	e := embeds[0]
	if e.Thumbnail == nil || e.Thumbnail.URL != g.Meta.Bloem.LogoURL {
		t.Errorf("thumbnail = %+v, want the logo", e.Thumbnail)
	}
	if e.Image == nil || e.Image.URL != g.Meta.Bloem.ImageURL {
		t.Errorf("image = %+v, want the still", e.Image)
	}
	if e.URL != g.Meta.Bloem.WatchURL {
		t.Errorf("url = %q, want the watch link", e.URL)
	}
	if !strings.HasSuffix(e.Title, " · Finale") {
		t.Errorf("title = %q, want the episode title after the number", e.Title)
	}
	if len(e.Fields) != 0 {
		t.Errorf("fields = %+v, want none", e.Fields)
	}
	want := "The last dance.\n\n★ 4.4 IMDb · Reality · 1 h 35 min\n[▶ Open in Silo](https://lib.example/item/series-tvdb-262805) • [TVDB]("
	if !strings.HasPrefix(e.Description, want) {
		t.Errorf("description =\n%q\nwant\n%q", e.Description, want)
	}
	if strings.Contains(e.Description, "Celebrities dance.") {
		t.Error("description carries the series synopsis as well as the episode's")
	}
	if e.Footer == nil || !strings.HasPrefix(e.Footer.Text, "TV Shows - International • ") {
		t.Errorf("footer = %+v, want the library first", e.Footer)
	}
}

// Without Bloem's extras (posters off, no data, generic webhooks) the embed is
// exactly Silo's: poster thumbnail, no large image, Silo's fields.
func TestBloemRichEmbedLeavesSiloEmbedWithoutExtras(t *testing.T) {
	g := bloemEpisodeGroup()
	raw, err := BuildServerChannelDiscordContent([]ContentGroup{g}, false)
	if err != nil {
		t.Fatal(err)
	}
	e := bloemDecodeEmbeds(t, raw)[0]
	if e.Thumbnail == nil || e.Thumbnail.URL != g.Meta.PosterURL || e.Image != nil {
		t.Errorf("thumbnail %+v image %+v, want Silo's poster and no image", e.Thumbnail, e.Image)
	}
	if len(e.Fields) == 0 || strings.Contains(e.Description, "Open in Silo") {
		t.Errorf("fields %+v description %q, want Silo's embed", e.Fields, e.Description)
	}
}

// A title that only repeats a number is left out; a real one is kept.
func TestBloemApplyEpisodeSkipsNumberedTitles(t *testing.T) {
	for title, want := range map[string]string{"Épisode 2347": "", "Episode 12": "", "#5": "", "TBA": "", "Finale": "Finale", "Episode 12: The Return": "Episode 12: The Return"} {
		var rich bloemRichContent
		bloemApplyEpisode(t.Context(), bloemNoArt{}, &rich, bloemEpisodeInfo{title: title})
		if rich.EpisodeTitle != want {
			t.Errorf("title %q -> %q, want %q", title, rich.EpisodeTitle, want)
		}
	}
}

type bloemNoArt struct{}

func (bloemNoArt) bloemDiscordArtURL(_ context.Context, _, _, _ string) string { return "" }
func (bloemNoArt) bloemWebBase(context.Context) string                         { return "" }

func TestBloemRealTextDropsPlaceholders(t *testing.T) {
	for in, want := range map[string]string{"TBA": "", " tbd ": "", "Finale": "Finale"} {
		if got := bloemRealText(in); got != want {
			t.Errorf("bloemRealText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBloemRuntimeLabel(t *testing.T) {
	for in, want := range map[int]string{42: "42 min", 60: "1 h", 95: "1 h 35 min", 120: "2 h"} {
		if got := bloemRuntimeLabel(in); got != want {
			t.Errorf("bloemRuntimeLabel(%d) = %q, want %q", in, got, want)
		}
	}
}
