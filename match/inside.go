package match

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"

	"github.com/C0PT3R/reelid/analyse"
	"github.com/C0PT3R/reelid/inside"
	"github.com/C0PT3R/reelid/tmdb"
)

// Stage 3: what the files say of themselves (see package inside), weighed
// beside what the paths say, and the IDs their .nfo files give. Every signal is optional: a query without
// any is matched as in stage 2.
//
// The weights below were tuned on the evaluator (cmd/evaluate -stage 3),
// on the user's library with its paths and its tags damaged in named
// ways; they are few and round on purpose, so that they don't fit that
// one library more than libraries in general.
const (
	// idScore is for the TMDB title the tags (or the paths) name by its
	// ID. With its name it wins by far (and is sure). Alone, it is less
	// than a name and a year: an ID tag copied from another file loses to
	// what the paths say; but with a year, or over a name that is only
	// near, it wins.
	idScore = 40
	// nameConflictSim: a title an ID names whose names are less alike
	// than this to the files' name disagrees with it.
	nameConflictSim = 0.5
	// hintScore is for the title a caller's hint names: enough to break
	// a near tie, never to make a match sure.
	hintScore = 5
	// tagWeight is how much a name from the title or show tag counts
	// beside the paths' name: clearly less, since a tag may be another
	// title's (a file re-used, a wrong release name), and a wrong tag must
	// not beat the paths' own name. Alone (no name from the paths), it
	// counts fully.
	tagWeight = 0.6
	// tagYearSim is how alike a candidate's name must be to the tag's,
	// and to the paths' name, for the tag's year to count when the paths
	// say none: the tag then only adds the year to a name both say.
	tagYearSim = 0.9
	// runtimeScore is for a film whose length is TMDB's runtime (within
	// runtimeNear); runtimeOffScore for one far from it (beyond
	// runtimeFar): another cut is rarely that far.
	runtimeScore    = 10
	runtimeOffScore = -10
	// lengthsScore is for a series whose episodes' lengths are mostly
	// TMDB's (lengthsFitShare of them within lengthNear); lengthsOffScore
	// for one where few are (under lengthsOffShare).
	lengthsScore    = 10
	lengthsOffScore = -10
)

// The tolerances on lengths, in minutes, and as a share of TMDB's
// length (the larger counts): TMDB's runtimes are rounded, and a film's
// cuts differ by some minutes.
const (
	runtimeNear, runtimeNearShare = 8, 0.10
	runtimeFar, runtimeFarShare   = 20, 0.25
	lengthNear, lengthNearShare   = 4, 0.15
	lengthsFitShare               = 0.6
	lengthsOffShare               = 0.25
	// lengthsSeasons is how many of a series' seasons on disk are fetched
	// from TMDB to compare lengths: two say enough, and keep the requests
	// few (each season is fetched once ever, through the cache).
	lengthsSeasons = 2
)

// Named is a name with its year (0 when unknown).
type Named struct {
	Name string
	Year int
}

// Episode is an episode's place: its season and number.
type Episode struct{ Season, Number int }

// The main audio track's language is not a signal, though it was meant
// as a weak one (for a title whose original language it is). Measured on
// the evaluator's library: with a small part for it, films were matched
// worse (0.4 to 0.7 points on the runs without a year: dubbed copies of
// a same-named title tip the balance their way) and series hardly better
// (0.2 points). inside.File still reads it.
//
// Chapters are not a signal either. Measured on the evaluator's library: TMDB
// knows nothing of chapters, so they can't tell two titles apart, and as
// a sign of a film or an episode they say less than the length (films
// from 0 to 30+ chapters, episodes too).

// addInside adds to q what the title's files say of themselves
// (Video.Inside), and what its .nfo files say: their IDs (before the
// paths'), the kind the files claim, their names and lengths.
func addInside(q *Query, t *analyse.Title) {
	var files []inside.File
	var videos []*analyse.Video
	for _, v := range t.Videos {
		if v.Inside != nil {
			files = append(files, *v.Inside)
			videos = append(videos, v)
		}
	}

	// IDs: the ones most files give, when few give others.
	ids := agreed(files, func(f inside.File) (kid, bool) { return kid{f.TMDBKind, f.TMDB}, f.TMDB > 0 })
	imdb := agreed(files, func(f inside.File) (string, bool) { return f.IMDB, f.IMDB != "" })
	q.addID(ID{Source: FromFile, TMDB: ids.id, TMDBKind: tmdb.Kind(ids.kind), IMDB: imdb})
	addNFOs(q, t)

	// The kind: when every video that claims one claims the same.
	q.Claimed = agreedAll(t.Videos, func(v *analyse.Video) (analyse.TitleKind, bool) {
		k := analyse.ClaimOf(v.Inside)
		return k, k != ""
	})

	// Names: the show tag's, and the title tag's read as a release name,
	// as the title's kind reads it. A series' title tags are often its
	// episodes' names: only a name most of its tagged episodes share
	// counts.
	for _, tag := range []func(inside.File) string{
		func(f inside.File) string { return f.Show },
		func(f inside.File) string { return f.Title },
	} {
		n, share := commonest(files, func(f inside.File) (Named, bool) {
			return tagName(tag(f), t.Kind)
		})
		if share > 0.5 && !slices.Contains(q.Tagged, n) {
			q.Tagged = append(q.Tagged, n)
		}
	}

	// Lengths: a film's whole video (not a part); an episode's file when
	// it is one episode; a series' usual video, when none is numbered.
	numbered := slices.ContainsFunc(t.Videos, func(v *analyse.Video) bool { return len(v.Episodes) > 0 })
	if t.Kind == analyse.Show && !numbered {
		var lengths []float64
		for _, f := range files {
			if f.Duration > 0 {
				lengths = append(lengths, f.Duration)
			}
		}
		if len(lengths) > 0 {
			slices.Sort(lengths)
			q.Runtime = lengths[len(lengths)/2]
		}
	}
	for i, f := range files {
		v := videos[i]
		if f.Duration <= 0 {
			continue
		}
		switch {
		case t.Kind == analyse.Show && v.Season >= 0 && len(v.Episodes) == 1:
			if q.Lengths == nil {
				q.Lengths = map[Episode]float64{}
			}
			q.Lengths[Episode{v.Season, v.Episodes[0]}] = f.Duration
		case t.Kind != analyse.Show && v.Part == 0 && q.Runtime == 0:
			q.Runtime = f.Duration
		}
	}
}

// kid is a TMDB ID with its kind.
type kid struct {
	kind string
	id   int
}

// addID adds a source's IDs, when it gives any.
func (q *Query) addID(id ID) {
	if id.TMDB > 0 || id.IMDB != "" {
		if id.TMDB == 0 {
			id.TMDBKind = ""
		}
		q.IDs = append(q.IDs, id)
	}
}

// addNFOs adds the IDs the title's .nfo files give (its videos' and its
// own, an episode's aside: its IDs are the episode's).
func addNFOs(q *Query, t *analyse.Title) {
	var nfos []analyse.NFO
	for _, v := range t.Videos {
		if v.NFO != nil {
			nfos = append(nfos, *v.NFO)
		}
	}
	nfos = append(nfos, t.NFOs...)
	nfos = slices.DeleteFunc(nfos, func(n analyse.NFO) bool { return n.OfEpisode })
	ids := agreed(nfos, func(n analyse.NFO) (kid, bool) { return kid{n.TMDBKind, n.TMDB}, n.TMDB > 0 })
	imdb := agreed(nfos, func(n analyse.NFO) (string, bool) { return n.IMDB, n.IMDB != "" })
	q.addID(ID{Source: FromNFO, TMDB: ids.id, TMDBKind: tmdb.Kind(ids.kind), IMDB: imdb})
}

// tagName is a tag's name as a title of kind reads it: a film the whole
// name ("Hunting Season 2 (2008)"), a series its name before a season's
// marker ("Hunting", season 2).
func tagName(s string, kind analyse.TitleKind) (Named, bool) {
	readings := analyse.ParseName(s)
	if len(readings) == 0 {
		return Named{}, false
	}
	r := readings[0]
	for _, o := range readings {
		if o.Kind == kind || kind == analyse.Film && o.Kind == "" {
			r = o
			break
		}
	}
	return Named{r.Name, r.Year}, true
}

// agreed is the value most items give, when no more than a third of
// those that give one give another; the zero value otherwise.
func agreed[F any, T comparable](items []F, value func(F) (T, bool)) T {
	v, share := commonest(items, value)
	if share < 2.0/3 {
		var zero T
		return zero
	}
	return v
}

// agreedAll is the value every item giving one gives; the zero value
// otherwise.
func agreedAll[F any, T comparable](items []F, value func(F) (T, bool)) T {
	v, share := commonest(items, value)
	if share < 1 {
		var zero T
		return zero
	}
	return v
}

// commonest is the value most items give, and the share of the items
// giving one that give it (0 when none does).
func commonest[F any, T comparable](items []F, value func(F) (T, bool)) (T, float64) {
	counts := map[T]int{}
	var order []T
	n := 0
	for _, f := range items {
		if v, ok := value(f); ok {
			if counts[v] == 0 {
				order = append(order, v)
			}
			counts[v]++
			n++
		}
	}
	var best T
	if n == 0 {
		return best, 0
	}
	best = slices.MaxFunc(order, func(a, b T) int { return cmp.Compare(counts[a], counts[b]) })
	return best, float64(counts[best]) / float64(n)
}

// lookIDs finds the titles the query's IDs name, each source's in
// turn: by its TMDB ID (in the kind the source says, or else in both
// kinds, the paths' first), and by its IMDb ID. A source's TMDB and
// IMDb IDs that name different titles, or two sources that name
// different titles, are a conflict: every title named is weighed, and
// the match is to check.
func (w *weighing) lookIDs(ctx context.Context, src tmdb.Source) error {
	same := func(a, b *tmdb.Details) bool { return a.ID == b.ID && a.Kind == b.Kind }
	var sources [][]*tmdb.Details
	for _, id := range w.q.IDs {
		var byTMDB, byIMDb []*tmdb.Details
		if id.TMDB > 0 {
			for _, kind := range kindsFor(id.TMDBKind, w.q.Kind) {
				d, err := src.Details(ctx, kind, id.TMDB)
				if errors.Is(err, tmdb.ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				byTMDB = append(byTMDB, d)
			}
		}
		if id.IMDB != "" {
			found, err := src.FindIMDb(ctx, id.IMDB)
			if err != nil && !errors.Is(err, tmdb.ErrNotFound) {
				return err
			}
			for _, kind := range kindsFor("", w.q.Kind) {
				for _, f := range found {
					if f.Kind != kind {
						continue
					}
					d, err := src.Details(ctx, f.Kind, f.ID)
					if errors.Is(err, tmdb.ErrNotFound) {
						continue
					}
					if err != nil {
						return err
					}
					byIMDb = append(byIMDb, d)
				}
			}
		}
		named := byTMDB
		switch {
		case len(byTMDB) == 0:
			named = byIMDb
		case len(byIMDb) > 0:
			both := slices.DeleteFunc(slices.Clone(byTMDB), func(d *tmdb.Details) bool {
				return !slices.ContainsFunc(byIMDb, func(o *tmdb.Details) bool { return same(d, o) })
			})
			if len(both) == 0 {
				w.idConflict = true
				named = append(slices.Clone(byTMDB), byIMDb...)
			} else {
				named = both
			}
		}
		if len(named) > 0 {
			sources = append(sources, named)
		}
	}
	for i, a := range sources {
		for _, b := range sources[:i] {
			if !slices.ContainsFunc(a, func(d *tmdb.Details) bool {
				return slices.ContainsFunc(b, func(o *tmdb.Details) bool { return same(d, o) })
			}) {
				w.idConflict = true
			}
		}
		for _, d := range a {
			if !slices.ContainsFunc(w.ids, func(o *tmdb.Details) bool { return same(d, o) }) {
				w.ids = append(w.ids, d)
			}
		}
	}
	return nil
}

// lookHint finds the title the caller's hint names, in its kind only.
func (w *weighing) lookHint(ctx context.Context, src tmdb.Source) error {
	h := w.q.Hint
	if h == nil || h.ID <= 0 || h.Kind != tmdb.Movie && h.Kind != tmdb.TV {
		return nil
	}
	d, err := src.Details(ctx, h.Kind, h.ID)
	if errors.Is(err, tmdb.ErrNotFound) {
		return nil
	}
	w.hint = d
	return err
}

// kindsFor are the kinds to look an ID up in: the source's, or both, the
// paths' first.
func kindsFor(said tmdb.Kind, paths analyse.TitleKind) []tmdb.Kind {
	switch {
	case said == tmdb.Movie || said == tmdb.TV:
		return []tmdb.Kind{said}
	case paths == analyse.Show:
		return []tmdb.Kind{tmdb.TV, tmdb.Movie}
	default:
		return []tmdb.Kind{tmdb.Movie, tmdb.TV}
	}
}

// runtimeFit weighs a film's length against TMDB's runtime.
func runtimeFit(seconds float64, runtime int) (int, string) {
	if seconds <= 0 || runtime <= 0 {
		return 0, ""
	}
	diff := math.Abs(seconds/60 - float64(runtime))
	switch {
	case diff <= max(runtimeNear, runtimeNearShare*float64(runtime)):
		return runtimeScore, "runtime"
	case diff > max(runtimeFar, runtimeFarShare*float64(runtime)):
		return runtimeOffScore, "runtime off"
	}
	return 0, ""
}

// lengthsFit weighs a series' episodes' lengths against TMDB's, for its
// first seasons on disk that TMDB has (lengthsSeasons of them, fetched
// once each through the cache).
func lengthsFit(ctx context.Context, src tmdb.Source, lengths map[Episode]float64, d *tmdb.Details) (int, string, error) {
	if len(lengths) == 0 || d.Kind != tmdb.TV {
		return 0, "", nil
	}
	has := map[int]bool{}
	for _, s := range d.Seasons {
		has[s.Number] = s.Episodes > 0
	}
	var seasons []int
	for e := range lengths {
		if e.Season > 0 && has[e.Season] && !slices.Contains(seasons, e.Season) {
			seasons = append(seasons, e.Season)
		}
	}
	slices.Sort(seasons)
	compared, fits := 0, 0
	for _, s := range seasons[:min(lengthsSeasons, len(seasons))] {
		eps, err := src.Season(ctx, d.ID, s)
		if errors.Is(err, tmdb.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, "", err
		}
		for _, e := range eps {
			sec, ok := lengths[Episode{s, e.Number}]
			if !ok || e.Runtime <= 0 {
				continue
			}
			compared++
			if math.Abs(sec/60-float64(e.Runtime)) <= max(lengthNear, lengthNearShare*float64(e.Runtime)) {
				fits++
			}
		}
	}
	if compared < 2 {
		return 0, "", nil
	}
	switch share := float64(fits) / float64(compared); {
	case share >= lengthsFitShare:
		return lengthsScore, "lengths fit", nil
	case share < lengthsOffShare:
		return lengthsOffScore, "lengths off", nil
	}
	return 0, "", nil
}
