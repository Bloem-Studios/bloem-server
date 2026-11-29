package notifications

import (
	"encoding/json"
	"testing"
)

type bloemTestEmbed struct {
	URL       string `json:"url"`
	Thumbnail *struct {
		URL string `json:"url"`
	} `json:"thumbnail"`
	Image *struct {
		URL string `json:"url"`
	} `json:"image"`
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
			Genres: []string{"Reality"}, RatingIMDB: 4.4},
	}
}

// A group with Bloem's extras gets the logo, a large image, the episode and the
// extra fields; the watch link becomes the title link.
func TestBloemRichEmbedAddsArtAndDetails(t *testing.T) {
	g := bloemEpisodeGroup()
	g.Meta.Bloem = bloemRichContent{
		LogoURL: "https://image.tmdb.org/t/p/w500/logo.png", ImageURL: "https://image.tmdb.org/t/p/w500/still.jpg",
		EpisodeTitle: "Finale", EpisodeAirDate: "28 Nov 2026", EpisodeOverview: "The last dance.",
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
	got := map[string]string{}
	for _, f := range e.Fields {
		got[f.Name] = f.Value
	}
	if v := got["Episode"]; v != "**Finale** · aired 28 Nov 2026\nThe last dance." {
		t.Errorf("Episode field = %q", v)
	}
	if got["Runtime"] != "1 h 35 min" || got["Library"] != "TV Shows - International" || got["Watch"] == "" || got["Rating"] == "" {
		t.Errorf("fields = %v", got)
	}
	if e.Fields[0].Name != "Episode" {
		t.Errorf("first field = %q, want Episode", e.Fields[0].Name)
	}
}

// Without Bloem's extras (posters off, no data, generic webhooks) the embed is
// exactly Silo's: poster thumbnail, no large image, no extra fields.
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
	for _, f := range e.Fields {
		if f.Name == "Episode" || f.Name == "Runtime" || f.Name == "Library" || f.Name == "Watch" {
			t.Errorf("unexpected Bloem field %q", f.Name)
		}
	}
}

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
