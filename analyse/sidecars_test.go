package analyse

import (
	"slices"
	"testing"
)

func TestSidecars(t *testing.T) {
	movie := []byte(`<movie><title>Quiet Harbor</title><uniqueid type="tmdb">4821</uniqueid></movie>`)
	episode := []byte(`<episodedetails><season>1</season><episode>2</episode></episodedetails>`)
	res := Analyse([]Entry{
		{Path: "Quiet Harbor (1995)/Quiet Harbor (1995) Bluray-1080p.mkv", Size: 1},
		{Path: "Quiet Harbor (1995)/movie.nfo", Data: movie},
		{Path: "Quiet Harbor (1995)/folder.jpg"},
		{Path: "Lantern Bay (2018)/tvshow.nfo", Data: []byte("https://www.themoviedb.org/tv/79")},
		{Path: "Lantern Bay (2018)/season01-poster.jpg"},
		{Path: "Lantern Bay (2018)/Season 1/season.nfo", Data: []byte(`<season><seasonnumber>1</seasonnumber></season>`)},
		{Path: "Lantern Bay (2018)/Season 1/Lantern Bay - S01E02 - Storm.mkv", Size: 1},
		{Path: "Lantern Bay (2018)/Season 1/Lantern Bay - S01E02 - Storm.nfo", Data: episode},
		{Path: "Lantern Bay (2018)/Season 1/Lantern Bay - S01E03.mkv", Size: 1},
		// A folder of two titles: its notes and art are no one's.
		{Path: "Quiet Harbor (1995) and Lantern Bay.nfo", Data: []byte("tt0004821")},
		{Path: "poster.jpg"},
		{Path: "Lantern Bay (2018)/notes.txt"},
	})
	byName := map[string]*Title{}
	for _, tt := range res.Titles {
		byName[tt.Name] = tt
	}
	q, l := byName["Quiet Harbor"], byName["Lantern Bay"]
	if q == nil || l == nil {
		t.Fatalf("titles: %+v", res.Titles)
	}
	if len(q.NFOs) != 1 || q.NFOs[0].Kind != "film" || q.NFOs[0].TMDB != 4821 || len(q.Artwork) != 1 {
		t.Errorf("film: nfos %+v, artwork %+v", q.NFOs, q.Artwork)
	}
	if len(l.NFOs) != 2 || l.NFOs[0].Path != "Lantern Bay (2018)/Season 1/season.nfo" && l.NFOs[1].Path != "Lantern Bay (2018)/Season 1/season.nfo" {
		t.Errorf("series: nfos %+v", l.NFOs)
	}
	if len(l.Artwork) != 1 || !l.Artwork[0].SeasonArt || l.Artwork[0].Season != 1 {
		t.Errorf("series: artwork %+v", l.Artwork)
	}
	for _, v := range l.Videos {
		has := v.NFO != nil
		if want := v.Episodes[0] == 2; has != want {
			t.Errorf("%s: nfo %+v", v.Path, v.NFO)
		}
		if has && (!v.NFO.OfEpisode || v.NFO.Episode != 2) {
			t.Errorf("%s: nfo %+v", v.Path, v.NFO)
		}
	}
	if !slices.Equal(res.Unattached, []string{"Quiet Harbor (1995) and Lantern Bay.nfo"}) {
		t.Errorf("unattached: %v", res.Unattached)
	}
	if !slices.Equal(res.Ignored, []string{"Lantern Bay (2018)/notes.txt", "poster.jpg"}) {
		t.Errorf("ignored: %v", res.Ignored)
	}
}
