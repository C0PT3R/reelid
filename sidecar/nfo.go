// Package sidecar reads the files beside a video that say what it is:
// .nfo files (Kodi's XML, or a release's text with database links) and
// artwork's names. It parses the bytes and names it is given; package
// analyse pairs the files with videos and titles by where they are.
//
// What these files say is evidence, as a name is: it can be wrong.
package sidecar

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// NFO is what an .nfo file says. Every field is empty when it doesn't
// say it.
type NFO struct {
	// Kind is the kind it claims: "film" (Kodi's <movie>, a link to a
	// TMDB film or a TVDB movie), "series" (<tvshow>, <episodedetails>,
	// <season>, a link to a TMDB or TVDB series); "" when it claims
	// none, or both.
	Kind string `json:"kind,omitempty"`
	// OfEpisode is an episode's .nfo (<episodedetails>): its IDs, title
	// and year are the episode's own, not its series'.
	OfEpisode bool `json:"ofEpisode,omitempty"`
	// Title and OriginalTitle are as written.
	Title         string `json:"title,omitempty"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	// Year is its <year>, or else the year of its first air or release
	// date.
	Year int `json:"year,omitempty"`
	// Season and Episode are an episode's numbers, or a season .nfo's
	// season; 0 when not said (tvshow.nfo's counts aren't read).
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
	// The IDs it gives; TMDBKind is "movie" or "tv" when it says.
	TMDB     int    `json:"tmdb,omitempty"`
	TMDBKind string `json:"tmdbKind,omitempty"`
	IMDB     string `json:"imdb,omitempty"`
	TVDB     int    `json:"tvdb,omitempty"`
}

// MaxNFO is the most of an .nfo ParseNFO reads; the rest is ignored.
const MaxNFO = 1 << 20

// ParseNFO reads an .nfo file: Kodi's XML (<movie>, <tvshow>,
// <episodedetails>, <season>), and in any .nfo, XML or not, links to
// TMDB, IMDb and TVDB pages, as release notes and Kodi's link files
// write them. It never fails: what it can't read stays empty.
func ParseNFO(data []byte) NFO {
	data = data[:min(len(data), MaxNFO)]
	var n NFO
	film, series := false, false
	if root, ok := readXML(data, &n); ok {
		switch root {
		case "movie":
			film = true
		case "tvshow", "season":
			series = true
		case "episodedetails":
			series, n.OfEpisode = true, true
		}
	}
	text := strings.ToLower(latin1(data))
	if n.IMDB == "" {
		if m := imdbLink.FindStringSubmatch(text); m != nil {
			n.IMDB = m[1]
		}
	}
	if m := tmdbLink.FindStringSubmatch(text); m != nil {
		kind := m[1]
		id, _ := strconv.Atoi(m[2])
		if n.TMDB == 0 {
			n.TMDB, n.TMDBKind = id, kind
		}
		film, series = film || kind == "movie", series || kind == "tv"
	}
	if m := tvdbLink.FindStringSubmatch(text); m != nil {
		film, series = film || strings.HasPrefix(m[1], "movie"), series || m[1] == "series"
		if id, err := strconv.Atoi(m[2]); err == nil && n.TVDB == 0 {
			n.TVDB = id
		}
	}
	if n.TMDBKind == "" && n.TMDB > 0 && !n.OfEpisode {
		switch {
		case film && !series:
			n.TMDBKind = "movie"
		case series && !film:
			n.TMDBKind = "tv"
		}
	}
	switch {
	case film && !series:
		n.Kind = "film"
	case series && !film:
		n.Kind = "series"
	}
	return n
}

// The links an .nfo may hold, lower-cased.
var (
	imdbLink = regexp.MustCompile(`imdb\.com/(?:[a-z]{2}/)?title/(tt\d{5,10})`)
	tmdbLink = regexp.MustCompile(`themoviedb\.org/(movie|tv)/(\d{1,9})`)
	tvdbLink = regexp.MustCompile(`thetvdb\.com/(?:dereferrer/)?(series|movies?)/([a-z0-9-]+)`)
)

// readXML reads Kodi's XML into n; the root element's name, and false
// when data isn't XML.
func readXML(data []byte, n *NFO) (string, bool) {
	start := bytes.IndexByte(data, '<')
	if start < 0 {
		return "", false
	}
	d := xml.NewDecoder(bytes.NewReader(data[start:]))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	root := ""
	depth := 0
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			depth++
			if depth == 1 {
				root = name
				continue
			}
			if depth != 2 {
				continue
			}
			var v string
			if err := d.DecodeElement(&v, &t); err != nil {
				return root, root != ""
			}
			depth--
			n.field(root, name, strings.TrimSpace(v), t.Attr)
		case xml.EndElement:
			depth--
			if depth == 0 {
				return root, true
			}
		}
	}
	return root, root != ""
}

// field reads one of the root's children.
func (n *NFO) field(root, name, v string, attrs []xml.Attr) {
	if v == "" {
		return
	}
	switch name {
	case "title":
		n.Title = v
	case "originaltitle":
		n.OriginalTitle = v
	case "year":
		if y := year(v); y > 0 {
			n.Year = y
		}
	case "premiered", "aired", "releasedate":
		if y := year(v); y > 0 && n.Year == 0 {
			n.Year = y
		}
	case "season", "seasonnumber":
		if root == "episodedetails" || root == "season" {
			n.Season, _ = strconv.Atoi(v)
		}
	case "episode":
		if root == "episodedetails" {
			n.Episode, _ = strconv.Atoi(v)
		}
	case "uniqueid":
		typ := ""
		for _, a := range attrs {
			if strings.EqualFold(a.Name.Local, "type") {
				typ = strings.ToLower(a.Value)
			}
		}
		n.id(typ, v)
	case "tmdbid":
		n.id("tmdb", v)
	case "imdbid", "imdb_id":
		n.id("imdb", v)
	case "tvdbid":
		n.id("tvdb", v)
	case "id":
		// Kodi's old <id>: an IMDb ID for a film, a TVDB one for a series.
		if strings.HasPrefix(v, "tt") {
			n.id("imdb", v)
		} else if root == "tvshow" {
			n.id("tvdb", v)
		}
	}
}

// id keeps an ID of type typ: the first of each.
func (n *NFO) id(typ, v string) {
	switch typ {
	case "tmdb", "themoviedb":
		if id, err := strconv.Atoi(v); err == nil && id > 0 && n.TMDB == 0 {
			n.TMDB = id
		}
	case "imdb":
		if m := imdbID.FindString(strings.ToLower(v)); m != "" && n.IMDB == "" {
			n.IMDB = m
		}
	case "tvdb":
		if id, err := strconv.Atoi(v); err == nil && id > 0 && n.TVDB == 0 {
			n.TVDB = id
		}
	}
}

var imdbID = regexp.MustCompile(`^tt\d{5,10}$`)

// year is the year a value starts with ("2008", "2008-09-26"); 0 for
// none.
func year(v string) int {
	if len(v) < 4 {
		return 0
	}
	y, err := strconv.Atoi(v[:4])
	if err != nil || y < 1880 || y > 2100 {
		return 0
	}
	return y
}

// latin1 is data as text: as it is when it is UTF-8, else read byte by
// byte (release notes are often in a DOS code page), enough for links.
func latin1(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for _, c := range data {
		b.WriteRune(rune(c))
	}
	return b.String()
}
