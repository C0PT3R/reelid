package analyse

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Episodes: the numbers a file name gives ("S01E02", "1x02", "Season 1
// Episode 2", multi-episode files such as "S01E01-E02"), and the season a
// folder stands for ("Season 1", "S01", "Saison 1", "Specials").

// mark is an episode's numbers found in a name, and where they are in it.
type mark struct {
	season     int   // -1 when the name doesn't say
	episodes   []int // one, or several for a multi-episode file
	start, end int   // the numbers' place in the name
}

// The episode notations, the most explicit first. Each match ends where
// further episodes of a multi-episode file may follow.
var (
	// "S01E02", "s1e2", "S01.E02", "S01 E02", "S01-E02".
	seasonEpisode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(s(\d{1,4})[ ._-]?e(\d{1,4}))`)
	// "1x02" (but not "1920x1080").
	crossed = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])((\d{1,2})x(\d{1,3}))`)
	// "Season 1 Episode 2", "Saison 1 Épisode 2".
	spelled = regexp.MustCompile(`(?i)(?:^|[^\pL0-9])((?:season|saison|staffel|temporada|stagione|seizoen)[ ._-]*(\d{1,4})[ ._,-]*(?:episode|épisode|episodio|folge|aflevering|ep)[ ._-]*(\d{1,4}))`)
	// "Episode 2", "Ep02", "E02": the season comes from the folder.
	episodeOnly = regexp.MustCompile(`(?i)(?:^|[^\pL0-9])((?:(?:episode|épisode|episodio|ep)[ ._-]?|e)(\d{1,4}))(?:[^\pL0-9]|$)`)
	// More episodes after the first: "-E03", " - E03", "E03", "-03",
	// "x03", "&E03", or with the season again: "-S01E03", " - S01E03".
	// A number after a spaced hyphen is the episode's name ("S07E14 - 46
	// Minutes"). Group 1 is the season, when written again; group 2 the
	// episode.
	nextEpisode = regexp.MustCompile(`(?i)^(?:-e?|[ ._]-[ ._]?e|e|[ ._]?&[ ._]?e?|x|[ ._]?-[ ._]?s(\d{1,4})[ ._]?e)(\d{1,4})`)
	// A bare episode number, said only in a season folder: "05 - Name",
	// "Show - 05 - Name", "Show 05".
	leadingNumber  = regexp.MustCompile(`^((\d{1,3}))(?:[ ._-]|$)`)
	numberInside   = regexp.MustCompile(` - ((\d{1,3}))(?:[- .\[(]|$)`)
	trailingNumber = regexp.MustCompile(`[ ._]((\d{1,3}))$`)
)

// findEpisode finds the episode numbers in a file name without its
// extension. inSeason says the file is in a season folder, where a bare
// number is an episode's too ("05 - Name").
func findEpisode(s string, inSeason bool) (mark, bool) {
	if m := seasonEpisode.FindStringSubmatchIndex(s); m != nil {
		return withNext(s, m, true), true
	}
	if m := spelled.FindStringSubmatchIndex(s); m != nil {
		return withNext(s, m, true), true
	}
	if m := crossed.FindStringSubmatchIndex(s); m != nil && !isResolutionAt(s, m[2]) {
		return withNext(s, m, true), true
	}
	if m := episodeOnly.FindStringSubmatchIndex(s); m != nil {
		return withNext(s, m, false), true
	}
	if inSeason {
		for _, re := range []*regexp.Regexp{leadingNumber, numberInside, trailingNumber} {
			if m := re.FindStringSubmatchIndex(s); m != nil {
				return withNext(s, m, false), true
			}
		}
	}
	return mark{}, false
}

// numberToken is a number between separators in a name.
var numberToken = regexp.MustCompile(`[ ._-]+(\d{1,4})(?:[ ._-]|$)`)

// afterName finds an episode number written right after the show's name
// in a season folder ("Show 783 MULTI Name" in "Show S19 MULTi"): the
// first number of the file name that the folder's name, or its name
// before its season marker, leads to. A year is not one.
func afterName(base, folder string) (mark, bool) {
	show := Key(parseName(folder).name)
	if show == "" {
		return mark{}, false
	}
	for _, m := range numberToken.FindAllStringSubmatchIndex(base, -1) {
		if Key(cleanName(base[:m[0]])) != show {
			continue
		}
		n, _ := strconv.Atoi(base[m[2]:m[3]])
		if n == 0 || m[3]-m[2] == 4 && n >= 1900 && n < 2100 {
			return mark{}, false
		}
		return mark{season: -1, episodes: []int{n}, start: m[2], end: m[3]}, true
	}
	return mark{}, false
}

// absoluteLead is a number before a name: "0749 Show " before "S18E03".
var absoluteLead = regexp.MustCompile(`^(\d{2,4})[ ._-]+\pL`)

// leadingAbsolute is the absolute number before a show's name and its
// season's numbers ("0749 Show S18E03"); 0 for none, or a year.
func leadingAbsolute(before string) int {
	m := absoluteLead.FindStringSubmatch(before)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if len(m[1]) == 4 && n >= 1900 && n < 2100 {
		return 0
	}
	return n
}

// episodeName is an episode's name in what follows its numbers in a file
// name (" - The Long Night 1080p", ".The.Long.Night.1080p.WEB"), up to the
// release's description; "" for none.
func episodeName(tail string) string {
	tail = strings.TrimLeft(tail, " -._")
	// releaseStart skips its first word (a name's); here the first may be
	// the release's already ("S01E02.1080p.WEB").
	end := releaseStart("x " + tail)
	end = max(end-2, 0)
	name := trimName(cleanName(tail[:end]))
	if !hasName(name) {
		return ""
	}
	return name
}

// trimName takes off what surrounds a name: spaces, dashes, quotes,
// brackets; but a closing parenthesis only when it closes nothing, so a
// part's mark keeps it ("Fun Run (2)", not "Fun Run (2").
func trimName(name string) string {
	for {
		before := name
		name = strings.Trim(name, " -._[]{}'\"")
		name = strings.TrimLeft(name, "(")
		name = strings.TrimRight(name, "(")
		if strings.HasSuffix(name, ")") && strings.Count(name, ")") > strings.Count(name, "(") {
			name = name[:len(name)-1]
		}
		if name == before {
			return name
		}
	}
}

// isResolutionAt says whether a "1x02"-like match at i is part of a
// longer number, as in a resolution ("1920x1080").
func isResolutionAt(s string, i int) bool {
	return i > 0 && s[i-1] >= '0' && s[i-1] <= '9'
}

// withNext makes a mark from a match: group 1 is the whole notation;
// with a season, groups 2 and 3 are the season and the episode, without
// one, group 2 is the episode. Episodes that follow are added: "E01-E03"
// is a range (1, 2, 3), "E01E02" a list.
func withNext(s string, m []int, hasSeason bool) mark {
	k := mark{season: -1, start: m[2], end: m[3]}
	ep := 2
	if hasSeason {
		k.season, _ = strconv.Atoi(s[m[4]:m[5]])
		ep = 3
	}
	first, _ := strconv.Atoi(s[m[2*ep]:m[2*ep+1]])
	k.episodes = []int{first}
	for {
		n := nextEpisode.FindStringSubmatchIndex(s[k.end:])
		if n == nil {
			break
		}
		after := k.end + n[1]
		if after < len(s) && isAlnum(s[after]) {
			break // "-1080p", "-02x": not an episode
		}
		if n[2] >= 0 {
			// The season again: only the same one continues the file.
			if season, _ := strconv.Atoi(s[k.end+n[2] : k.end+n[3]]); !hasSeason || season != k.season {
				break
			}
		}
		next, _ := strconv.Atoi(s[k.end+n[4] : k.end+n[5]])
		last := k.episodes[len(k.episodes)-1]
		if next <= last || next > last+50 {
			break
		}
		if strings.Contains(s[k.end:k.end+n[4]], "-") {
			for e := last + 1; e < next; e++ {
				k.episodes = append(k.episodes, e)
			}
		}
		k.episodes = append(k.episodes, next)
		k.end = after
	}
	return k
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// Season folders: "Season 1", "Saison 01", "Staffel 1", "S01", "Season1".
// A release's season pack ("Show.S01.1080p.WEB-GROUP") counts too.
var (
	seasonWord = regexp.MustCompile(`(?i)^(?:season|saison|staffel|temporada|stagione|seizoen|series|sæson|säsong|sezon|kausi)[ ._-]*(\d{1,4})(?:$|[^0-9])`)
	seasonS    = regexp.MustCompile(`(?i)^s(\d{1,4})$`)
	// A season pack's marker after its name: "Show.S01.1080p", "Show
	// S-01 MULTi", "Show - Saison 2", "Show.Season.3.WEB".
	seasonPack = regexp.MustCompile(`(?i)(?:^|[ ._-])(?:s-?|(?:season|saison|staffel|temporada|stagione|seizoen)[ ._-]*)(\d{1,2})(?:$|[ ._()\[-])`)
)

// packName is the name before a season pack folder's marker
// ("Show.S01.1080p" is "Show"); "" when the folder has none ("Season 1",
// "S01") or isn't a pack.
func packName(folder string) string {
	if _, ok := seasonFolder(folder); !ok {
		return ""
	}
	m := seasonPack.FindStringIndex(folder)
	if m == nil || !hasName(folder[:m[0]]) {
		return ""
	}
	return folder[:m[0]]
}

// packOnly says whether a folder is a season's only by a marker after a
// name ("Show.S01.1080p", "Hunting Season 2 (2008)"), not by its whole name
// ("Season 1", "S01", "Specials"): such a name may be a title's own.
func packOnly(name string) bool {
	clean := crossSeed.ReplaceAllString(name, "")
	if specials[strings.ToLower(strings.TrimSpace(clean))] || seasonWord.MatchString(clean) || seasonS.MatchString(clean) {
		return false
	}
	_, ok := seasonFolder(name)
	return ok
}

// specials are the names of season 0's folder.
var specials = map[string]bool{"specials": true, "special": true, "speciaux": true, "spéciaux": true, "season 0": true}

// crossSeed is the mark a cross-seeding tool puts after a folder's name:
// "--" and eight hexadecimal digits ("S02--8d89089f").
var crossSeed = regexp.MustCompile(`--[0-9a-f]{8}$`)

// seasonFolder says which season a folder name stands for.
func seasonFolder(name string) (int, bool) {
	name = crossSeed.ReplaceAllString(name, "")
	if specials[strings.ToLower(strings.TrimSpace(name))] {
		return 0, true
	}
	for _, re := range []*regexp.Regexp{seasonWord, seasonS} {
		if m := re.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n, true
		}
	}
	if m := seasonPack.FindStringSubmatch(name); m != nil {
		if _, episode := findEpisode(name, false); !episode {
			n, _ := strconv.Atoi(m[1])
			return n, true
		}
	}
	return 0, false
}

// A run of numbered files: "Show - 05 - Name", "Show 05", "05 - Name".
var (
	runDashed   = regexp.MustCompile(`^(.*?\S) - (\d{1,3})(?:[- \[(]|$)`)
	runTrailing = regexp.MustCompile(`^(.*?\S)[ ._](0\d|\d{3})(?:[ ._\[(-]|$)`)
	runLeading  = regexp.MustCompile(`^(0\d|\d{3})(?:[ ._-]|$)`)
	yearIn      = regexp.MustCompile(`(?:^|\D)(?:19|20)\d\d(?:\D|$)`)
	// site is a web site's name before a release's ("www.Example.org - ").
	site = regexp.MustCompile(`(?i)(?:^|[^a-z])www\.|\.(?:com|org|net|to|cc|io)\b`)
	// numberAfterName is a number after a name and " - ", before an
	// episode's marker ("Show - 01 - Episode 1").
	numberAfterName = regexp.MustCompile(`^(.*\S) - \d{1,3}$`)
)

// numberedRuns reads as episodes the files outside season folders that
// write no episode marker but are a run of one name and a number: two or
// more videos of one folder, named alike but for their numbers, all
// different ("Show - 01", "Show - 02"; "01 - Pilot", "02 - Name"). Their
// season is unsaid (-1), as for "Episode 2" outside a season folder. A
// number must be written as an episode's, after " - " or with its
// leading zero: "Saga 2" and "Saga 3" are sequels; and no year may
// follow a number written without it ("Saga - 2 (2005)" is a film's).
// A number after a name and " - ", before an episode's own marker, is
// left out of the show's name ("Show - 01 - Episode 1").
func numberedRuns(videos []*video) {
	type run struct {
		xs   []*video
		nums []int
		at   [][2]int // the number's place in each base
	}
	runs := map[[2]string]*run{}
	var order [][2]string
	for _, x := range videos {
		if x.episode && !x.inSeason && x.marked {
			if m := numberAfterName.FindStringSubmatch(x.file.name); m != nil {
				x.file.name = m[1]
				x.own.name = m[1]
			}
		}
		if x.episode || x.inSeason || x.v.Extra != "" {
			continue
		}
		prefix, at, n, ok := runNumber(x.base)
		if !ok || site.MatchString(prefix) {
			continue
		}
		if padded := at[1]-at[0] >= 2; !padded && yearIn.MatchString(x.base[at[1]:]) {
			continue
		}
		k := [2]string{x.dir, Key(prefix)}
		r := runs[k]
		if r == nil {
			r = &run{}
			runs[k] = r
			order = append(order, k)
		}
		r.xs, r.nums, r.at = append(r.xs, x), append(r.nums, n), append(r.at, at)
	}
	for _, k := range order {
		r := runs[k]
		seen := map[int]bool{}
		for _, n := range r.nums {
			seen[n] = true
		}
		if len(r.xs) < 2 || len(seen) < len(r.xs) {
			continue
		}
		for i, x := range r.xs {
			at := r.at[i]
			x.episode = true
			x.v.Season = -1
			x.v.Episodes = []int{r.nums[i]}
			if k[1] != "" {
				x.file = parseName(x.base[:at[0]])
			} else {
				x.file = named{} // named by its folder
			}
			tail := x.base[at[1]:]
			x.v.Version = strings.Trim(tail[releaseStart(tail):], " -._()[]")
			x.v.Name = episodeName(tail)
			x.own = x.file
		}
	}
}

// runNumber finds a run's number in a file's name: the name before it,
// the number's place, and the number.
func runNumber(base string) (string, [2]int, int, bool) {
	for _, re := range []*regexp.Regexp{runDashed, runTrailing, runLeading} {
		m := re.FindStringSubmatchIndex(base)
		if m == nil {
			continue
		}
		g := 2 // the number's group
		prefix := ""
		if re != runLeading {
			g, prefix = 4, base[m[2]:m[3]]
		}
		// "Site.12.Years.a.Name": a number that starts a dotted name.
		if end := m[g+1]; end+1 < len(base) && base[end] == '.' && unicode.IsLetter(rune(base[end+1])) {
			continue
		}
		n, _ := strconv.Atoi(base[m[g]:m[g+1]])
		return prefix, [2]int{m[g], m[g+1]}, n, true
	}
	return "", [2]int{}, 0, false
}
