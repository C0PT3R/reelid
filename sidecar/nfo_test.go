package sidecar

import "testing"

func TestParseNFO(t *testing.T) {
	for _, tt := range []struct {
		name string
		data string
		want NFO
	}{
		{"kodi movie", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<movie>
  <title>Quiet Harbor 2</title><originaltitle>Le Port 2</originaltitle><year>2008</year>
  <uniqueid type="tmdb" default="true">4821</uniqueid><uniqueid type="imdb">tt0004821</uniqueid>
  <actor><name>Someone</name><role>title</role></actor>
</movie>`, NFO{Kind: "film", Title: "Quiet Harbor 2", OriginalTitle: "Le Port 2", Year: 2008, TMDB: 4821, TMDBKind: "movie", IMDB: "tt0004821"}},
		{"kodi tvshow: its season and episode are counts", `<tvshow><title>Lantern Bay</title><premiered>2018-01-04</premiered>
<season>3</season><episode>30</episode><uniqueid type="tvdb">461194</uniqueid><uniqueid type="tmdb">79</uniqueid></tvshow>`,
			NFO{Kind: "series", Title: "Lantern Bay", Year: 2018, TMDB: 79, TMDBKind: "tv", TVDB: 461194}},
		{"kodi episode: its IDs are its own", `<episodedetails><title>Storm</title><season>2</season><episode>5</episode>
<aired>2021-03-04</aired><uniqueid type="tmdb">555</uniqueid></episodedetails>`,
			NFO{Kind: "series", OfEpisode: true, Title: "Storm", Year: 2021, Season: 2, Episode: 5, TMDB: 555}},
		{"kodi season", `<season><seasonnumber>2</seasonnumber><title>Season 2</title></season>`,
			NFO{Kind: "series", Title: "Season 2", Season: 2}},
		{"old ids", `<movie><id>tt0004821</id><tmdbid>4821</tmdbid></movie>`,
			NFO{Kind: "film", IMDB: "tt0004821", TMDB: 4821, TMDBKind: "movie"}},
		{"kodi link file", "https://www.themoviedb.org/tv/79-lantern-bay\n", NFO{Kind: "series", TMDB: 79, TMDBKind: "tv"}},
		{"release notes, a DOS code page", "\xdb\xdb\xb2 GRP \xb2\xdb\xdb\r\n  IMDB ....: https://www.imdb.com/title/tt0004821/\r\n" +
			"  TVDB ....: https://thetvdb.com/dereferrer/series/461194\r\n", NFO{Kind: "series", IMDB: "tt0004821", TVDB: 461194}},
		{"a tvdb slug", "https://thetvdb.com/series/lantern-bay", NFO{Kind: "series"}},
		{"both kinds", `<movie><title>X</title></movie> https://www.themoviedb.org/tv/79`, NFO{Title: "X", TMDB: 79, TMDBKind: "tv"}},
		{"nothing", "Encoded by GRP. Enjoy.", NFO{}},
		{"broken xml", `<movie><title>Quiet Harbor`, NFO{Kind: "film"}},
	} {
		if got := ParseNFO([]byte(tt.data)); got != tt.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func TestArtwork(t *testing.T) {
	for _, tt := range []struct {
		name string
		art  bool
		want Art
	}{
		{"poster.jpg", true, Art{Season: -1}},
		{"Quiet Harbor (1995)-fanart.png", true, Art{Season: -1}},
		{"folder.JPG", true, Art{Season: -1}},
		{"season02-poster.jpg", true, Art{SeasonArt: true, Season: 2}},
		{"season-specials-banner.jpg", true, Art{SeasonArt: true, Season: 0}},
		{"season-all-poster.jpg", true, Art{SeasonArt: true, Season: -1}},
		{"screenshot.jpg", false, Art{}},
		{"poster.txt", false, Art{}},
	} {
		got, ok := Artwork(tt.name)
		if ok != tt.art || got != tt.want {
			t.Errorf("%s: got %+v %v, want %+v %v", tt.name, got, ok, tt.want, tt.art)
		}
	}
}
