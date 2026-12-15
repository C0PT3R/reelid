package analyse

import (
	"slices"
	"strconv"
	"testing"

	"github.com/C0PT3R/reelid/inside"
)

// kindName is a title as "kind name year".
func kindName(t *Title) string {
	s := string(t.Kind) + " " + t.Name
	if t.Year != 0 {
		s += " " + strconv.Itoa(t.Year)
	}
	return s
}

func names(ts []*Title) []string {
	var out []string
	for _, t := range ts {
		out = append(out, kindName(t))
	}
	return out
}

func TestReadings(t *testing.T) {
	// A folder whose name reads as a season pack's, its video without
	// episode numbers: a film first, season 2 of "Hunting" too.
	res := Analyse([]Entry{{Path: "Hunting Season 2 (2008) [tmdbid-4821]/Hunting Season 2 (2008) Bluray-1080p.mkv"}})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Hunting Season 2 2008"}) {
		t.Fatalf("titles %v", got)
	}
	if res.Titles[0].IDs.TMDB != "4821" || res.Titles[0].Videos[0].Version != "Bluray-1080p" {
		t.Errorf("film read as %+v, version %q", res.Titles[0].IDs, res.Titles[0].Videos[0].Version)
	}
	if len(res.Ambiguous) != 1 || len(res.Ambiguous[0]) != 2 || res.Ambiguous[0][0][0] != res.Titles[0] {
		t.Fatalf("ambiguous: %+v", res.Ambiguous)
	}
	other := res.Ambiguous[0][1]
	if got := names(other); !slices.Equal(got, []string{"series Hunting"}) || other[0].Videos[0].Season != 2 {
		t.Errorf("other reading %v, season %d", got, other[0].Videos[0].Season)
	}

	// A release's folder in it, read as a season pack's too.
	res = Analyse([]Entry{{Path: "Hunting Season 2 (2008)/Hunting.Season.2.2008.1080p.BluRay.x264-GRP/Hunting Season 2 (2008) Bluray-1080p.mkv"}})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Hunting Season 2 2008"}) || len(res.Ambiguous) != 1 {
		t.Errorf("nested: %v, %d ambiguous", got, len(res.Ambiguous))
	}

	// Such a film's file without a folder: read whole.
	res = Analyse([]Entry{{Path: "Hunting Season 2 (2008) Bluray-1080p.mkv"}, {Path: "Lantern.Bay.S02.1080p.mkv"}})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Hunting Season 2 2008", "film Lantern Bay S02"}) || len(res.Ambiguous) != 0 {
		t.Errorf("loose: %v, %d ambiguous", got, len(res.Ambiguous))
	}

	// Two such folders: two films, or one series of two seasons.
	res = Analyse([]Entry{
		{Path: "Hunting Season 2 (2008)/Hunting Season 2 (2008).mkv"},
		{Path: "Hunting Season 3 (2010)/Hunting Season 3 (2010).mkv"},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Hunting Season 2 2008", "film Hunting Season 3 2010"}) {
		t.Errorf("titles %v", got)
	}
	if len(res.Ambiguous) != 1 || !slices.Equal(names(res.Ambiguous[0][1]), []string{"series Hunting"}) || len(res.Ambiguous[0][1][0].Videos) != 2 {
		t.Errorf("ambiguous: %+v", res.Ambiguous)
	}
	if res.Library != Films {
		t.Errorf("library %s, from the first readings", res.Library)
	}

	// A pack whose videos are numbered is a season; the others, read as
	// they always were, aren't doubled.
	res = Analyse([]Entry{
		{Path: "Lantern.Bay.S02.1080p.WEB-GRP/Lantern.Bay.S02E03.1080p.WEB-GRP.mkv"},
		{Path: "Season 2 (2008)/Some Name.mkv"},
		{Path: "Quiet Harbor (1995)/Quiet Harbor (1995).mkv"},
	})
	if len(res.Ambiguous) != 0 {
		t.Errorf("ambiguous: %v", names(res.Ambiguous[0][0]))
	}
}

func TestPackEvidence(t *testing.T) {
	film := &inside.File{Kind: "film"}
	series := &inside.File{Kind: "series", Season: 2, Episode: 1}
	for _, tt := range []struct {
		name    string
		entries []Entry
		want    []string
	}{
		{"a film's file", []Entry{{Path: "Hunting Season 2 (2008)/Hunting Season 2 (2008).mkv", Inside: film}}, []string{"film Hunting Season 2 2008"}},
		{"an episode's file", []Entry{{Path: "Hunting Season 2 (2008)/Hunting Season 2 (2008).mkv", Inside: series}}, []string{"series Hunting"}},
		{"a film's .nfo", []Entry{
			{Path: "Hunting Season 2 (2008)/Hunting Season 2 (2008).mkv"},
			{Path: "Hunting Season 2 (2008)/movie.nfo", Data: []byte("<movie><title>Hunting Season 2</title></movie>")},
		}, []string{"film Hunting Season 2 2008"}},
	} {
		res := Analyse(tt.entries)
		if got := names(res.Titles); !slices.Equal(got, tt.want) || len(res.Ambiguous) != 0 {
			t.Errorf("%s: %v, %d ambiguous; want %v", tt.name, got, len(res.Ambiguous), tt.want)
		}
	}
}

func TestClaims(t *testing.T) {
	// A film's file in a series' season folder is a film of its own.
	res := Analyse([]Entry{
		{Path: "Harbor Lights/Season 01/Harbor Lights S01E01.mkv"},
		{Path: "Harbor Lights/Season 01/Harbor Lights S01E02.mkv"},
		{Path: "Harbor Lights/Season 01/Quiet Harbor (1995).mkv", Inside: &inside.File{Kind: "film"}},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Quiet Harbor 1995", "series Harbor Lights"}) {
		t.Errorf("film in a season: %v", got)
	}
	for _, tt := range res.Titles {
		if tt.Kind == Show && len(tt.Videos) != 2 {
			t.Errorf("series kept %d videos", len(tt.Videos))
		}
		if tt.Kind == Film && (tt.Videos[0].Season != 0 || tt.Videos[0].Episodes != nil) {
			t.Errorf("film's video numbered: %+v", tt.Videos[0])
		}
	}

	// But not one whose name writes an episode's numbers.
	res = Analyse([]Entry{
		{Path: "Harbor Lights/Season 01/Harbor Lights S01E01.mkv", Inside: &inside.File{Kind: "film"}},
		{Path: "Harbor Lights/Season 01/Harbor Lights S01E02.mkv"},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"series Harbor Lights"}) {
		t.Errorf("numbered episode: %v", got)
	}

	// A film's folder whose files all claim episodes is a series', its
	// episodes numbered by their tags.
	ep := func(e int) *inside.File { return &inside.File{Kind: "series", Season: 1, Episode: e} }
	res = Analyse([]Entry{
		{Path: "Northern Line (2019)/Northern Line (2019) - a.mkv", Inside: ep(1)},
		{Path: "Northern Line (2019)/Northern Line (2019) - b.mkv", Inside: ep(2)},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"series Northern Line 2019"}) {
		t.Fatalf("all episodes: %v", got)
	}
	if v := res.Titles[0].Videos; v[0].Season != 1 || !slices.Equal(v[1].Episodes, []int{2}) {
		t.Errorf("numbers: %+v %+v", v[0], v[1])
	}

	// One episode's file among a film's versions leaves, named by its
	// show tag.
	res = Analyse([]Entry{
		{Path: "Quiet Harbor (1995)/Quiet Harbor (1995) Bluray-1080p.mkv"},
		{Path: "Quiet Harbor (1995)/Quiet Harbor (1995) WEBDL-720p.mkv", Inside: &inside.File{Kind: "series", Season: 3, Episode: 4, Show: "Harbor Lights"}},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"series Harbor Lights", "film Quiet Harbor 1995"}) {
		t.Errorf("an episode among versions: %v", got)
	}

	// A show tag alone claims nothing: a film's file may carry one.
	res = Analyse([]Entry{{Path: "Quiet Harbor (1995)/Quiet Harbor (1995).mkv", Inside: &inside.File{Kind: "series", Show: "Quiet Harbor"}}})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Quiet Harbor 1995"}) {
		t.Errorf("show tag: %v", got)
	}

	// A series' .nfo beside a title laid out as a film's.
	res = Analyse([]Entry{
		{Path: "Northern Line (2019)/Northern Line (2019).mkv"},
		{Path: "Northern Line (2019)/tvshow.nfo", Data: []byte("<tvshow><title>Northern Line</title></tvshow>")},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"series Northern Line 2019"}) || res.Titles[0].Videos[0].Season != -1 {
		t.Errorf("tvshow.nfo: %v", got)
	}
	// Its video's own claim counts first.
	res = Analyse([]Entry{
		{Path: "Northern Line (2019)/Northern Line (2019).mkv", Inside: &inside.File{Kind: "film"}},
		{Path: "Northern Line (2019)/tvshow.nfo", Data: []byte("<tvshow><title>Northern Line</title></tvshow>")},
	})
	if got := names(res.Titles); !slices.Equal(got, []string{"film Northern Line 2019"}) {
		t.Errorf("file over .nfo: %v", got)
	}
}
