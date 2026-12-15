package analyse

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Readings: a folder whose name reads as a season pack's ("Show.S01.
// 1080p", "Hunting Season 2 (2008)") may be a title's own, its "Season 2"
// part of the name. Its videos decide when they can: numbered episodes
// make it a season; a file's (or else an .nfo's) claim makes it a film's
// or a season. When nothing decides, the library is read both ways, and
// the files read otherwise keep both readings (Result.Ambiguous), for
// matching to choose.

// analyse reads the library, twice when some folders read two ways.
func (in *input) analyse() Result {
	p := in.run(nil)
	film, ambiguous := in.packs(p)
	if len(film) > 0 {
		p = in.run(film)
	}
	if len(ambiguous) == 0 {
		return p.res
	}
	plain := maps.Clone(film)
	if plain == nil {
		plain = map[string]bool{}
	}
	maps.Copy(plain, ambiguous)
	return combine(p.res, in.run(plain).res, ambiguous)
}

// packs are the season packs' folders that may be titles' instead: those
// the evidence says are a film's (film), and those nothing decides.
func (in *input) packs(p *pass) (film, ambiguous map[string]bool) {
	byPack := map[string][]*video{}
	var order []string
	for _, x := range p.videos {
		if x.packDir == "" || x.v.Extra != "" {
			continue
		}
		if _, ok := byPack[x.packDir]; !ok {
			order = append(order, x.packDir)
		}
		byPack[x.packDir] = append(byPack[x.packDir], x)
	}
	for _, dir := range order {
		xs := byPack[dir]
		if slices.ContainsFunc(xs, func(x *video) bool { return len(x.v.Episodes) > 0 }) {
			continue // numbered episodes: a season
		}
		var to *map[string]bool
		switch in.packClaim(dir, xs) {
		case Show:
			continue
		case Film:
			to = &film
		default:
			to = &ambiguous
		}
		if *to == nil {
			*to = map[string]bool{}
		}
		for _, x := range xs {
			for _, d := range x.packDirs {
				(*to)[d] = true
			}
		}
	}
	return film, ambiguous
}

// packClaim is what a pack's evidence says it is: its videos' files'
// claims when they agree, else its .nfo files' (below it too); "" when
// they say nothing, or disagree.
func (in *input) packClaim(dir string, xs []*video) TitleKind {
	var files []TitleKind
	for _, x := range xs {
		if k := fileClaim(x.v.Inside); k != "" {
			files = append(files, k)
		}
	}
	if len(files) > 0 {
		return agreed(files)
	}
	var nfos []TitleKind
	for i := range in.nfos {
		if within(path.Dir(in.nfos[i].Path), dir) {
			if k := nfoClaim(&in.nfos[i]); k != "" {
				nfos = append(nfos, k)
			}
		}
	}
	return agreed(nfos)
}

// agreed is the one kind all claims are; "" for none, or several.
func agreed(kinds []TitleKind) TitleKind {
	if len(kinds) == 0 || slices.ContainsFunc(kinds, func(k TitleKind) bool { return k != kinds[0] }) {
		return ""
	}
	return kinds[0]
}

// combine makes one result of two readings of a library: a's as a pack's
// folders are read today, b's with the ambiguous ones read as titles'.
// The titles both read alike are kept once; the others make sets of
// titles over the same files, each with its two readings. The first is
// b's (the films) when it reads each ambiguous folder as one title, a's
// (the seasons) otherwise.
func combine(a, b Result, ambiguous map[string]bool) Result {
	inB := map[string]bool{}
	for _, t := range b.Titles {
		inB[signature(t)] = true
	}
	inA := map[string]bool{}
	for _, t := range a.Titles {
		inA[signature(t)] = true
	}
	res := Result{Unattached: a.Unattached, Ignored: a.Ignored}
	// The titles read otherwise, a's first, joined by the files they
	// share into sets.
	var rest []*Title
	side := map[*Title]bool{} // true for b's
	for _, t := range a.Titles {
		if inB[signature(t)] {
			res.Titles = append(res.Titles, t)
		} else {
			rest = append(rest, t)
		}
	}
	for _, t := range b.Titles {
		if !inA[signature(t)] {
			rest = append(rest, t)
			side[t] = true
		}
	}
	parent := make([]int, len(rest))
	for i := range parent {
		parent[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owner := map[string]int{}
	for i, t := range rest {
		for _, v := range slices.Concat(t.Videos, t.Extras) {
			if j, ok := owner[v.Path]; ok {
				parent[root(i)] = root(j)
			} else {
				owner[v.Path] = i
			}
		}
	}
	sets := map[int][2][]*Title{}
	var order []int
	for i, t := range rest {
		r := root(i)
		s, ok := sets[r]
		if !ok {
			order = append(order, r)
		}
		if side[t] {
			s[1] = append(s[1], t)
		} else {
			s[0] = append(s[0], t)
		}
		sets[r] = s
	}
	for _, r := range order {
		s := sets[r]
		if len(s[0]) == 0 || len(s[1]) == 0 {
			res.Titles = append(res.Titles, s[0]...) // read one way only after all
			continue
		}
		first, other := s[0], s[1]
		if !slices.ContainsFunc(other, func(t *Title) bool { return !ambiguous[t.Folder] }) {
			first, other = other, first
		}
		sortTitles(first)
		sortTitles(other)
		res.Titles = append(res.Titles, first...)
		res.Ambiguous = append(res.Ambiguous, Readings{first, other})
	}
	res.Library = libraryKind(res.Titles)
	sortTitles(res.Titles)
	return res
}

// signature is what tells a title as read: its kind, name, year, IDs,
// folder, and its files with their numbers.
func signature(t *Title) string {
	var b strings.Builder
	b.WriteString(string(t.Kind) + "|" + t.Name + "|" + strconv.Itoa(t.Year) + "|" + t.IDs.TMDB + "|" + t.IDs.IMDB + "|" + t.IDs.TVDB + "|" + t.Folder)
	for _, v := range t.Videos {
		b.WriteString("|" + v.Path + ":" + strconv.Itoa(v.Season) + ":" + episodesKey(v.Episodes, "") + ":" + strconv.Itoa(v.Part))
	}
	for _, v := range t.Extras {
		b.WriteString("|x:" + v.Path)
	}
	return b.String()
}
