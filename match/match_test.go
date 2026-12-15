package match

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/C0PT3R/reelid/analyse"
	"github.com/C0PT3R/reelid/inside"
	"github.com/C0PT3R/reelid/sidecar"
	"github.com/C0PT3R/reelid/tmdb"
)

// fake is a made-up TMDB: its titles, searched by their names' keys.
type fake struct {
	titles   []tmdb.Details
	seasons  map[[2]int][]tmdb.Episode // by series ID and season number
	orders   map[int][]tmdb.Order      // by series ID
	groups   map[string][]tmdb.OrderSeason
	searches int
	details  int
}

func (f *fake) Search(_ context.Context, kind tmdb.Kind, query string, year int) ([]tmdb.Found, error) {
	f.searches++
	var out []tmdb.Found
	for _, t := range f.titles {
		if t.Kind != kind || year > 0 && t.Year != year {
			continue
		}
		for _, n := range t.Names() {
			if k := analyse.Key(n); k != "" && (k == query || contains(k, query)) {
				out = append(out, t.Found)
				break
			}
		}
	}
	return out, nil
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s[:len(sub)] == sub || contains(s[1:], sub))
}

func (f *fake) Details(_ context.Context, kind tmdb.Kind, id int) (*tmdb.Details, error) {
	f.details++
	for _, t := range f.titles {
		if t.Kind == kind && t.ID == id {
			d := t
			return &d, nil
		}
	}
	return nil, tmdb.ErrNotFound
}

func (f *fake) Season(_ context.Context, id, number int) ([]tmdb.Episode, error) {
	eps, ok := f.seasons[[2]int{id, number}]
	if !ok {
		return nil, tmdb.ErrNotFound
	}
	return eps, nil
}

func (f *fake) FindIMDb(_ context.Context, imdb string) ([]tmdb.Found, error) {
	var out []tmdb.Found
	for _, t := range f.titles {
		if t.IMDB == imdb {
			out = append(out, t.Found)
		}
	}
	return out, nil
}

func (f *fake) Orders(_ context.Context, id int) ([]tmdb.Order, error) {
	return f.orders[id], nil
}

func (f *fake) OrderSeasons(_ context.Context, order string) ([]tmdb.OrderSeason, error) {
	g, ok := f.groups[order]
	if !ok {
		return nil, tmdb.ErrNotFound
	}
	return g, nil
}

func film(id int, name string, year int, popularity float64, names ...string) tmdb.Details {
	return tmdb.Details{Found: tmdb.Found{ID: id, Kind: tmdb.Movie, Name: name, OriginalName: name, Year: year, Popularity: popularity},
		Translations: names}
}

func series(id int, name string, year int, popularity float64, seasons ...int) tmdb.Details {
	d := tmdb.Details{Found: tmdb.Found{ID: id, Kind: tmdb.TV, Name: name, OriginalName: name, Year: year, Popularity: popularity}}
	for i, n := range seasons {
		d.Seasons = append(d.Seasons, tmdb.Season{Number: i + 1, Episodes: n})
	}
	return d
}

var library = &fake{titles: []tmdb.Details{
	film(1, "Quiet Harbor", 1998, 20),
	film(2, "Quiet Harbor", 2019, 30), // a remake
	film(3, "Quiet Harbor 2", 2001, 10),
	film(4, "The Copper Lantern", 2005, 5, "La Lanterne de cuivre"),
	film(5, "Seven Bridges", 2012, 3),
	series(10, "Northern Line", 2010, 40, 10, 10, 8),
	series(11, "Northern Line", 2021, 50, 6), // a reboot
	series(12, "Lantern Keepers", 2015, 2, 12),
}}

func TestMatch(t *testing.T) {
	tests := []struct {
		name string
		q    Query
		id   int
		conf Confidence
	}{
		{"name and year", Query{Kind: analyse.Film, Name: "Quiet Harbor", Year: 1998}, 1, Sure},
		{"the remake by its year", Query{Kind: analyse.Film, Name: "Quiet Harbor", Year: 2019}, 2, Sure},
		{"same name, no year: the most popular, to check", Query{Kind: analyse.Film, Name: "Quiet Harbor"}, 2, Check},
		{"sequel number", Query{Kind: analyse.Film, Name: "Quiet Harbor 2", Year: 2001}, 3, Sure},
		{"year one off", Query{Kind: analyse.Film, Name: "Seven Bridges", Year: 2013}, 5, Sure},
		{"without its article", Query{Kind: analyse.Film, Name: "Copper Lantern", Year: 2005}, 4, Sure},
		{"a translation", Query{Kind: analyse.Film, Name: "La lanterne de cuivre", Year: 2005}, 4, Sure},
		{"punctuation and case", Query{Kind: analyse.Film, Name: "seven.bridges", Year: 2012}, 5, Sure},
		{"series with its year", Query{Kind: analyse.Show, Name: "Northern Line", Year: 2010}, 10, Sure},
		{"series by its seasons", Query{Kind: analyse.Show, Name: "Northern Line", Episodes: map[int]int{1: 10, 3: 8}}, 10, Sure},
		{"reboot by its seasons", Query{Kind: analyse.Show, Name: "Northern Line", Episodes: map[int]int{1: 6}}, 11, Check},
		{"a country after the name", Query{Kind: analyse.Show, Name: "Lantern Keepers (US)", Year: 2015}, 12, Sure},
		{"seasons numbered on, still a series", Query{Kind: analyse.Show, Name: "Lantern Keepers", Year: 2015, Episodes: map[int]int{1: 40}}, 12, Sure},
		{"kind unknown", Query{Name: "Lantern Keepers"}, 12, Sure},
		{"wrong kind from the paths", Query{Kind: analyse.Film, Name: "Lantern Keepers", Year: 2015}, 12, Sure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Match(context.Background(), library, tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if res.Best == nil || res.Best.ID != tt.id || res.Confidence != tt.conf {
				t.Errorf("got %+v (%s), want %d (%s)", res.Best, res.Confidence, tt.id, tt.conf)
			}
			if res.Confidence == Sure && len(res.Others) > 0 {
				t.Errorf("sure, with others to check: %+v", res.Others)
			}
		})
	}
}

func TestNoMatch(t *testing.T) {
	for _, q := range []Query{{Name: ""}, {Name: "!!"}, {Kind: analyse.Film, Name: "Nothing Like It", Year: 2000}} {
		res, err := Match(context.Background(), library, q)
		if err != nil {
			t.Fatal(err)
		}
		if res.Confidence != None || res.Best != nil {
			t.Errorf("%+v: got %+v (%s), want none", q, res.Best, res.Confidence)
		}
	}
}

func TestCloseCandidatesToCheck(t *testing.T) {
	res, err := Match(context.Background(), library, Query{Kind: analyse.Film, Name: "Quiet Harbor"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Others) == 0 || res.Others[0].ID != 1 {
		t.Errorf("others: got %+v, want the 1998 film first", res.Others)
	}
}

func TestFewDetails(t *testing.T) {
	f := &fake{titles: library.titles}
	if _, err := Match(context.Background(), f, Query{Kind: analyse.Film, Name: "Quiet Harbor"}); err != nil {
		t.Fatal(err)
	}
	if f.details > weighed {
		t.Errorf("%d details fetched, want at most %d", f.details, weighed)
	}
	f.searches = 0
	if _, err := Match(context.Background(), f, Query{Kind: analyse.Film, Name: "Quiet Harbor", Year: 1998}); err != nil {
		t.Fatal(err)
	}
	if f.searches != 1 {
		t.Errorf("%d searches, want 1: the year found the name", f.searches)
	}
}

func TestSimilarity(t *testing.T) {
	tests := []struct {
		a, b string
		want float64
	}{
		{"quiet harbor", "quiet harbor", 1},
		{"spider man", "spiderman", 0.95},
		{"the copper lantern", "copper lantern", 0.9},
		{"part ii", "part 2", 1},
		{"quiet harbor", "quiet harbor 2", 0.6},
		{"quiet harbor", "loud harbor", 0.25},
		{"one", "two", 0},
		{"lantern gardans", "lantern gardens", 0.8},
		{"copper moths", "copper moth", 0.8},
		{"moths", "moth", 0}, // too short to forgive
	}
	for _, tt := range tests {
		if got := similarity(tt.a, tt.b); got != tt.want {
			t.Errorf("similarity(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestSeasonsFit(t *testing.T) {
	seasons := []tmdb.Season{{Number: 0, Episodes: 2}, {Number: 1, Episodes: 10}, {Number: 2, Episodes: 8}}
	tests := []struct {
		disk map[int]int
		want int
	}{
		{map[int]int{1: 10, 2: 8}, fitScore},
		{map[int]int{0: 5, 1: 3}, fitScore},
		{map[int]int{1: 12}, overScore},
		{map[int]int{3: 1}, misfitScore},
		{map[int]int{0: 1}, 0},
	}
	for _, tt := range tests {
		if got, _ := seasonsFit(tt.disk, seasons); got != tt.want {
			t.Errorf("seasonsFit(%v) = %d, want %d", tt.disk, got, tt.want)
		}
	}
}

func TestQueryOf(t *testing.T) {
	title := &analyse.Title{Kind: analyse.Show, Name: "Northern Line", Videos: []*analyse.Video{
		{Season: 1, Episodes: []int{1}}, {Season: 1, Episodes: []int{9, 10}}, {Season: 2, Episodes: []int{3}}, {Season: -1},
	}}
	q := QueryOf(title)
	if q.Episodes[1] != 10 || q.Episodes[2] != 3 || len(q.Episodes) != 2 {
		t.Errorf("episodes: got %v", q.Episodes)
	}
}

// insideLibrary is a made-up TMDB for the files' own signals: two films
// of one name (lengths, languages and an IMDb ID apart), and two series
// of one name whose episodes' lengths differ.
func insideLibrary() *fake {
	a := film(21, "Glass Orchard", 1987, 10)
	a.Runtime, a.Language, a.IMDB = 95, "fr", "tt0000021"
	b := film(25, "Glass Orchard", 2016, 30)
	b.Runtime, b.Language = 128, "en"
	c := film(23, "Unlisted Picture", 2003, 1) // a name no search finds
	c.Name, c.OriginalName = "Something Else Entirely", "Something Else Entirely"
	s1 := series(31, "Harbor Lights", 1999, 5, 6)
	s2 := series(32, "Harbor Lights", 2022, 20, 6)
	return &fake{
		titles: []tmdb.Details{a, b, c, s1, s2},
		seasons: map[[2]int][]tmdb.Episode{
			{31, 1}: episodes(6, 50),
			{32, 1}: episodes(6, 24),
		},
	}
}

// episodes are a season's n episodes, each of runtime minutes.
func episodes(n, runtime int) []tmdb.Episode {
	var out []tmdb.Episode
	for i := 1; i <= n; i++ {
		out = append(out, tmdb.Episode{Number: i, Runtime: runtime})
	}
	return out
}

func TestMatchInside(t *testing.T) {
	short := map[Episode]float64{{1, 1}: 23 * 60, {1, 2}: 24 * 60, {1, 3}: 25 * 60}
	tests := []struct {
		name string
		q    Query
		id   int
	}{
		{"same name, no year: the length", Query{Kind: analyse.Film, Name: "Glass Orchard", Runtime: 96 * 60}, 21},
		{"same name, no year: the tag's year", Query{Kind: analyse.Film, Name: "Glass Orchard", Tagged: []Named{{"Glass Orchard", 1987}}}, 21},
		{"a name no search finds, by its tagged ID", Query{Kind: analyse.Film, Name: "Unlisted Picture", IDs: []ID{{Source: FromFile, TMDB: 23, TMDBKind: tmdb.Movie}}}, 23},
		{"by its IMDb ID", Query{Kind: analyse.Film, Name: "Glass Orchard", IDs: []ID{{Source: FromPath, IMDB: "tt0000021"}}}, 21},
		{"a wrong tag loses to the paths' name and year", Query{Kind: analyse.Film, Name: "Glass Orchard", Year: 2016, Tagged: []Named{{"Harbor Lights", 1999}}}, 25},
		{"series of one name, by episodes' lengths", Query{Kind: analyse.Show, Name: "Harbor Lights", Episodes: map[int]int{1: 3}, Lengths: short}, 32},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Match(context.Background(), insideLibrary(), tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if res.Best == nil || res.Best.ID != tt.id {
				t.Errorf("got %+v, want %d", res.Best, tt.id)
			}
		})
	}
}

func TestQueryOfInside(t *testing.T) {
	files := map[string]inside.File{
		"a": {Duration: 1400, Title: "Harbor.Lights.S01E01.720p.WEB-GRP", Language: "en", TMDB: 32, TMDBKind: "tv", Kind: "series"},
		"b": {Duration: 1450, Title: "The Second One", Language: "en"},
		"c": {Duration: 2900, Title: "Harbor.Lights.S01E03E04.720p.WEB-GRP", Language: "en"},
		"d": {Duration: 1420, Title: "Harbor.Lights.S01E05.720p.WEB-GRP", Language: "fr"},
	}
	in := func(p string) *inside.File { f := files[p]; return &f }
	title := &analyse.Title{Kind: analyse.Show, Name: "Harbor Lights", Videos: []*analyse.Video{
		{Path: "a", Season: 1, Episodes: []int{1}, Inside: in("a")}, {Path: "b", Season: 1, Episodes: []int{2}, Inside: in("b")},
		{Path: "c", Season: 1, Episodes: []int{3, 4}, Inside: in("c")}, {Path: "d", Season: 1, Episodes: []int{5}, Inside: in("d")},
	}}
	q := QueryOf(title)
	if want := []ID{{Source: FromFile, TMDB: 32, TMDBKind: tmdb.TV}}; !slices.Equal(q.IDs, want) {
		t.Errorf("IDs: got %+v, want %+v", q.IDs, want)
	}
	if q.Claimed != analyse.Show {
		t.Errorf("claimed: got %q, want the series the tagged episode claims", q.Claimed)
	}
	if len(q.Tagged) != 1 || q.Tagged[0] != (Named{"Harbor Lights", 0}) {
		t.Errorf("tagged: got %+v, want the release name most episodes share", q.Tagged)
	}
	if len(q.Lengths) != 3 || q.Lengths[Episode{1, 2}] != 1450 {
		t.Errorf("lengths: got %v, want the three one-episode files", q.Lengths)
	}

	// A film's title tag read as a film's name, though a season's marker
	// is in it; each source's IDs, the strongest first.
	film := &analyse.Title{Kind: analyse.Film, Name: "Hunting Season 2", Year: 2008, IDs: analyse.IDs{TMDB: "78"}, Videos: []*analyse.Video{
		{Path: "f", Inside: &inside.File{Duration: 4560, Title: "Hunting Season 2 (2008) MULTI 1080p x265-GRP"},
			NFO: &analyse.NFO{Path: "f.nfo", NFO: sidecar.NFO{TMDB: 77, TMDBKind: "movie"}}},
	}}
	q = QueryOf(film)
	if len(q.Tagged) != 1 || q.Tagged[0] != (Named{"Hunting Season 2", 2008}) || q.Runtime != 4560 {
		t.Errorf("tagged %+v runtime %v: want the tag's whole name, and the length", q.Tagged, q.Runtime)
	}
	if want := []ID{{Source: FromNFO, TMDB: 77, TMDBKind: tmdb.Movie}, {Source: FromPath, TMDB: 78}}; !slices.Equal(q.IDs, want) {
		t.Errorf("IDs: got %+v, want %+v", q.IDs, want)
	}
	// An episode's .nfo gives its own IDs, not the series'.
	show := &analyse.Title{Kind: analyse.Show, Name: "Harbor Lights", Videos: []*analyse.Video{
		{Path: "e", Season: 1, Episodes: []int{1}, NFO: &analyse.NFO{Path: "e.nfo", NFO: sidecar.NFO{OfEpisode: true, TMDB: 901}}},
	}}
	if q := QueryOf(show); q.IDs != nil {
		t.Errorf("IDs: got %+v from an episode's .nfo", q.IDs)
	}
	// A season read from a folder's name alone: its videos' usual length.
	pack := &analyse.Title{Kind: analyse.Show, Name: "Hunting", Videos: []*analyse.Video{
		{Path: "p", Season: 2, Inside: &inside.File{Duration: 4560}},
	}}
	if q := QueryOf(pack); q.Runtime != 4560 {
		t.Errorf("runtime: got %v, want the unnumbered video's", q.Runtime)
	}
}

func TestPick(t *testing.T) {
	one := func(n int) *analyse.Title { return &analyse.Title{Videos: make([]*analyse.Video, n)} }
	res := func(c Confidence, score int) Result { return Result{Confidence: c, Best: &Candidate{Score: score}} }
	for _, tt := range []struct {
		name     string
		readings analyse.Readings
		results  [][]Result
		want     int
	}{
		{"sure beats to check", analyse.Readings{{one(1)}, {one(1)}}, [][]Result{{res(Check, 80)}, {res(Sure, 70)}}, 1},
		{"both sure: the higher score", analyse.Readings{{one(1)}, {one(1)}}, [][]Result{{res(Sure, 65)}, {res(Sure, 70)}}, 1},
		{"a tie keeps the first", analyse.Readings{{one(1)}, {one(1)}}, [][]Result{{res(Sure, 70)}, {res(Sure, 70)}}, 0},
		{"per video", analyse.Readings{{one(2)}, {one(1), one(1)}}, [][]Result{{res(Sure, 70)}, {res(Sure, 90), {Confidence: None}}}, 0},
	} {
		if got := Pick(tt.readings, tt.results); got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestRuntimeFit(t *testing.T) {
	for _, tt := range []struct {
		minutes float64
		runtime int
		want    int
	}{{95, 95, runtimeScore}, {102, 95, runtimeScore}, {110, 95, 0}, {130, 95, runtimeOffScore}, {95, 0, 0}, {0, 95, 0}} {
		if got, _ := runtimeFit(tt.minutes*60, tt.runtime); got != tt.want {
			t.Errorf("runtimeFit(%v min, %d) = %d, want %d", tt.minutes, tt.runtime, got, tt.want)
		}
	}
}

func TestNearNames(t *testing.T) {
	f := &fake{titles: []tmdb.Details{
		series(20, "Copper Moth", 2019, 5, 8),
		film(22, "Harbor Lights Return", 2011, 9),
	}}
	tests := []struct {
		name string
		q    Query
		id   int
		conf Confidence
	}{
		// A plural's "s" the search doesn't forgive: searched again
		// without it; a slip alone is never sure.
		{"plural slip", Query{Kind: analyse.Show, Name: "Copper Moths"}, 20, Check},
		{"season's number after the name", Query{Kind: analyse.Show, Name: "Copper Moth 01"}, 20, Check},
		{"a name that starts the other, alone of its kind", Query{Kind: analyse.Film, Name: "Harbor Lights", Year: 2011}, 22, Sure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Match(context.Background(), f, tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if res.Best == nil || res.Best.ID != tt.id || res.Confidence != tt.conf {
				t.Errorf("got %+v (%s), want %d (%s)", res.Best, res.Confidence, tt.id, tt.conf)
			}
		})
	}
}

func TestNotSureWhenLengthsSayNo(t *testing.T) {
	// The best by far, but its length far from TMDB's, beside a namesake:
	// to check. Alone of its name: sure all the same.
	best := Candidate{ID: 30, Score: 60, Why: []string{"name", "year", "runtime off"}, nameSim: 1}
	namesake := Candidate{ID: 31, Score: 30, Why: []string{"name", "year off"}, nameSim: 1}
	other := Candidate{ID: 32, Score: 20, Why: []string{"name"}, nameSim: 0.4}
	if res := decide([]Candidate{best, namesake}); res.Confidence != Check {
		t.Errorf("beside a namesake: %s, want to check", res.Confidence)
	}
	if res := decide([]Candidate{best, other}); res.Confidence != Sure {
		t.Errorf("alone of its name: %s, want sure", res.Confidence)
	}
}

func TestTranslatedTitleFoundByItsDetails(t *testing.T) {
	// Searched by its French name, the film comes after others whose own
	// names are nearer; its translation is only known from its details.
	var titles []tmdb.Details
	for i := range 8 {
		titles = append(titles, film(40+i, fmt.Sprintf("Le Phare %d", i+2), 2013, float64(20-i)))
	}
	truth := film(60, "The Lighthouse Keeper", 2013, 1)
	truth.Translations = []string{"Le Phare"}
	titles = append(titles, truth)
	f := &fake{titles: titles} // it finds titles by their translations too, as TMDB does
	res, err := Match(context.Background(), f, Query{Kind: analyse.Film, Name: "Le Phare", Year: 2013})
	if err != nil {
		t.Fatal(err)
	}
	if res.Best == nil || res.Best.ID != 60 {
		t.Errorf("got %+v (%s), want 60", res.Best, res.Confidence)
	}
}

func TestReasonsToCheck(t *testing.T) {
	tests := []struct {
		name  string
		cands []Candidate
		want  []Reason
	}{
		{"length off beside a namesake",
			[]Candidate{{ID: 30, Score: 60, Why: []string{"name", "year", "runtime off"}, nameSim: 1},
				{ID: 31, Score: 30, Why: []string{"name", "year off"}, nameSim: 1}},
			[]Reason{ReasonRuntimeOff}},
		{"weak and near",
			[]Candidate{{ID: 40, Score: 35, Why: []string{"name"}, nameSim: 0.7}},
			[]Reason{ReasonWeak, ReasonNameNear}},
		{"two of one name",
			[]Candidate{{ID: 50, Score: 70, Why: []string{"name", "year ±1"}, nameSim: 1},
				{ID: 51, Score: 62, Why: []string{"name", "year ±1"}, nameSim: 1}},
			[]Reason{ReasonClose, ReasonYearOff}},
		{"seasons TMDB doesn't have, other kind",
			[]Candidate{{ID: 60, Score: 45, Why: []string{"other kind", "name", "seasons misfit"}, nameSim: 1}},
			[]Reason{ReasonWeak, ReasonOtherKind, ReasonSeasonsMisfit}},
	}
	for _, tt := range tests {
		res := decide(tt.cands)
		if res.Confidence != Check || !slices.Equal(res.Reasons, tt.want) {
			t.Errorf("%s: %s %v, want to check %v", tt.name, res.Confidence, res.Reasons, tt.want)
		}
	}
	sure := decide([]Candidate{{ID: 70, Score: 90, Why: []string{"name", "year"}, nameSim: 1}})
	if sure.Confidence != Sure || sure.Reasons != nil {
		t.Errorf("sure: %s %v, want no reasons", sure.Confidence, sure.Reasons)
	}
}

// An unsure series match is settled by its episodes' names: the series
// whose name is nearest isn't the one whose episodes the files name.
func TestEpisodeNamesSettle(t *testing.T) {
	near := series(501, "Lantern High", 2022, 50, 3)
	right := series(502, "KEEPER - Lantern: The Story of a Lighthouse", 2022, 10, 3)
	f := &fake{titles: []tmdb.Details{near, right},
		seasons: map[[2]int][]tmdb.Episode{
			{501, 1}: {{Number: 1, Name: "Homecoming"}, {Number: 2, Name: "Prom"}, {Number: 3, Name: "Finals"}},
			{502, 1}: {{Number: 1, Name: "The Storm"}, {Number: 2, Name: "Turn the Light"}, {Number: 3, Name: "The Keeper's Log"}},
		}}
	var entries []analyse.Entry
	for _, p := range []string{"Lantern (2022)/Season 1/Lantern (2022) - S01E01 - The Storm.mkv",
		"Lantern (2022)/Season 1/Lantern (2022) - S01E02 - Turn the Light.mkv",
		"Lantern (2022)/Season 1/Lantern (2022) - S01E03 - The Keeper's Log.mkv"} {
		entries = append(entries, analyse.Entry{Path: p, Size: 1})
	}
	res := analyse.Analyse(entries)
	q := QueryOf(res.Titles[0])
	if len(q.EpisodeNames) != 3 {
		t.Fatalf("episode names: %v", q.EpisodeNames)
	}
	// The search finds both by "lantern".
	r, err := Match(context.Background(), f, q)
	if err != nil {
		t.Fatal(err)
	}
	if r.Best == nil || r.Best.ID != 502 || !slices.Contains(r.Best.Why, "episode names") {
		t.Errorf("best: %+v", r.Best)
	}
}

// sourcesLibrary is a made-up TMDB where one number is a film's ID and a
// series' too, and two films share a name.
func sourcesLibrary() *fake {
	a := film(13, "Hunting Season 2", 2008, 10)
	a.Runtime = 76
	b := series(13, "Ledger Saber", 1955, 2, 3) // the same number, as a series
	b.Runtime = 25
	c := film(14, "Paper Comet", 2011, 20)
	c.Runtime = 101
	d := film(15, "Paper Comet", 2011, 19) // a namesake of the same year
	d.Runtime = 98
	e := film(16, "Brass Meadow", 1999, 5)
	e.Runtime = 120
	return &fake{titles: []tmdb.Details{a, b, c, d, e}}
}

func TestSourcesWeighed(t *testing.T) {
	path := func(id int) []ID { return []ID{{Source: FromPath, TMDB: id}} }
	tests := []struct {
		name    string
		q       Query
		id      int
		kind    tmdb.Kind
		conf    Confidence
		reasons []Reason
	}{
		{"an ID without a kind, looked up in both: the film's name and length win over the series reading",
			Query{Kind: analyse.Show, Name: "Hunting", Episodes: map[int]int{2: 0}, IDs: path(13), Runtime: 76 * 60},
			13, tmdb.Movie, Sure, nil},
		{"the film reading, sure",
			Query{Kind: analyse.Film, Name: "Hunting Season 2", Year: 2008, IDs: path(13), Runtime: 76 * 60},
			13, tmdb.Movie, Sure, nil},
		{"two sources, two titles",
			Query{Kind: analyse.Film, Name: "Paper Comet", Year: 2011, IDs: []ID{{Source: FromFile, TMDB: 14, TMDBKind: tmdb.Movie}, {Source: FromPath, TMDB: 15}}},
			14, tmdb.Movie, Check, []Reason{ReasonIDConflict}},
		{"the files claim a series, the match is a film",
			Query{Kind: analyse.Film, Name: "Brass Meadow", Year: 1999, Claimed: analyse.Show},
			16, tmdb.Movie, Check, []Reason{ReasonKindConflict}},
		{"an ID alone, against the name and the length",
			Query{Kind: analyse.Film, Name: "Copper Dawn", Year: 1999, IDs: []ID{{Source: FromFile, TMDB: 16, TMDBKind: tmdb.Movie}}, Runtime: 80 * 60},
			16, tmdb.Movie, Check, []Reason{ReasonNameConflict}},
		{"a hint breaks a near tie, and isn't sure",
			Query{Kind: analyse.Film, Name: "Paper Comet", Year: 2011, Hint: &Hint{Kind: tmdb.Movie, ID: 15}},
			15, tmdb.Movie, Check, nil},
		{"a hint is not looked up as the other kind",
			Query{Kind: analyse.Film, Name: "Brass Meadow", Year: 1999, Hint: &Hint{Kind: tmdb.TV, ID: 16}},
			16, tmdb.Movie, Sure, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Match(context.Background(), sourcesLibrary(), tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if res.Best == nil || res.Best.ID != tt.id || res.Best.Kind != tt.kind || res.Confidence != tt.conf {
				t.Fatalf("got %+v (%s %v), want %s %d (%s)", res.Best, res.Confidence, res.Reasons, tt.kind, tt.id, tt.conf)
			}
			for _, r := range tt.reasons {
				if !slices.Contains(res.Reasons, r) {
					t.Errorf("reasons %v, want %s among them", res.Reasons, r)
				}
			}
		})
	}
}
