package analyse

import (
	"slices"

	"github.com/C0PT3R/reelid/inside"
)

// Evidence: what a video's file and its .nfo claim it is, a film or an
// episode, weighed against what the layout says. The file's claim counts
// first, then its .nfo's, then the layout's: a film's file in a season
// folder is a film, an episode's file in a film's folder an episode. A
// title whose files all say so changes its kind; otherwise the files
// that say otherwise leave it, as titles of their own.
//
// Measured on a library of 20,871 probed videos: the claims below were
// right every time (1,386 episodes, 23 films); a show tag alone was
// wrong on the one film that carried one, so it claims nothing.

// fileClaim is the kind a video's tags claim clearly: a film (an MP4
// film's media type, a film's ID), or an episode by its season or
// episode tags or its series' TMDB ID; "" for none.
func fileClaim(f *inside.File) TitleKind {
	switch {
	case f == nil:
		return ""
	case f.Kind == "film":
		return Film
	case f.Kind == "series" && (f.Season > 0 || f.Episode > 0 || f.TMDBKind == "tv"):
		return Show
	}
	return ""
}

// nfoClaim is the kind an .nfo claims; "" for none.
func nfoClaim(n *NFO) TitleKind {
	switch {
	case n == nil:
		return ""
	case n.Kind == "film":
		return Film
	case n.Kind == "series":
		return Show
	}
	return ""
}

// claim is what a video's evidence says it is: its file's claim, else
// its .nfo's.
func (x *video) claim() TitleKind {
	if k := fileClaim(x.v.Inside); k != "" {
		return k
	}
	return nfoClaim(x.v.NFO)
}

// layoutKind is what the layout says a video is.
func (x *video) layoutKind() TitleKind {
	if x.episode {
		return Show
	}
	return Film
}

// wants is the kind a video's evidence turns it into against its layout;
// "" when it says nothing else. A film's claim doesn't undo the episode
// numbers its own name writes ("Show S01E02").
func (x *video) wants() TitleKind {
	switch c := x.claim(); {
	case c == Film && x.episode && !x.marked:
		return Film
	case c == Show && !x.episode:
		return Show
	}
	return ""
}

// flipTo makes a video the kind its evidence says: a film loses its
// episode's numbers; an episode takes its tags' (or else its .nfo's)
// when its name gave none.
func (x *video) flipTo(kind TitleKind) {
	v := x.v
	if kind == Film {
		x.episode = false
		v.Season, v.Episodes, v.Absolute, v.Name = -1, nil, 0, ""
		return
	}
	x.episode = true
	season, episode := 0, 0
	if f := v.Inside; f != nil {
		season, episode = f.Season, f.Episode
	}
	if n := v.NFO; n != nil && n.OfEpisode && season == 0 && episode == 0 {
		season, episode = n.Season, n.Episode
	}
	if v.Season < 0 && season > 0 {
		v.Season = season
	}
	if len(v.Episodes) == 0 && episode > 0 {
		v.Episodes = []int{episode}
	}
}

// leave takes a video out of its folder's title: it is a title of its
// own, named by its file (a film), or by its show tag, its collection
// tag, its .nfo or else its file (an episode).
func (x *video) leave() {
	x.titleAt, x.releaseAt = -1, nil
	if !x.episode {
		x.file = parseNameAs(x.base, false)
		x.v.Version = x.file.rest
		return
	}
	x.file = x.own
	var names []string
	if f := x.v.Inside; f != nil {
		names = append(names, f.Show, f.Collection)
	}
	for _, s := range names {
		if r := ParseName(s); len(r) > 0 {
			x.file = named{name: r[0].Name, year: r[0].Year, ids: r[0].IDs}
			return
		}
	}
}

// weighClaims weighs each title's videos' claims against its layout: a
// title whose videos all end up of the other kind changes its kind; the
// videos that alone say otherwise leave it, for titles of their own.
func weighClaims(byKey map[string]*Title, keys *[]string, members map[*Title][]*video) {
	for _, key := range slices.Clone(*keys) {
		t := byKey[key]
		xs := members[t]
		var moved []*video
		kinds := map[TitleKind]bool{}
		for _, x := range xs {
			k := x.layoutKind()
			if w := x.wants(); w != "" {
				k = w
				moved = append(moved, x)
			}
			kinds[k] = true
		}
		if len(moved) == 0 {
			continue
		}
		if len(kinds) == 1 {
			for _, x := range moved {
				x.flipTo(x.wants())
			}
			t.Kind = moved[0].layoutKind()
			continue
		}
		// Those left keep the title, read again without the others.
		var keep []*video
		for _, x := range xs {
			if !slices.Contains(moved, x) {
				keep = append(keep, x)
			}
		}
		*t = Title{Kind: Film}
		for _, x := range keep {
			t.add(x)
		}
		members[t] = keep
		for _, x := range moved {
			x.flipTo(x.wants())
			x.leave()
			k := titleKey(x)
			other, ok := byKey[k]
			if !ok {
				other = &Title{Kind: Film}
				byKey[k] = other
				*keys = append(*keys, k)
			}
			other.add(x)
			members[other] = append(members[other], x)
		}
	}
}

// weighTitleNFOs changes the kind of a title whose own .nfo files
// (movie.nfo, tvshow.nfo…) agree on the other kind, when no video of it
// claims anything itself; a film's .nfo doesn't undo the episode numbers
// its videos' names write.
func weighTitleNFOs(titles []*Title, videos []*video) {
	byVideo := map[*Video]*video{}
	for _, x := range videos {
		byVideo[x.v] = x
	}
	for _, t := range titles {
		var kind TitleKind
		agree := true
		for i := range t.NFOs {
			k := nfoClaim(&t.NFOs[i])
			if k == "" {
				continue
			}
			agree = agree && (kind == "" || k == kind)
			kind = k
		}
		if !agree || kind == "" || kind == t.Kind {
			continue
		}
		var xs []*video
		for _, v := range t.Videos {
			x := byVideo[v]
			if x == nil || x.claim() != "" || kind == Film && x.marked {
				xs = nil
				break
			}
			xs = append(xs, x)
		}
		if len(xs) == 0 {
			continue
		}
		for _, x := range xs {
			x.flipTo(kind)
		}
		t.Kind = kind
	}
}
