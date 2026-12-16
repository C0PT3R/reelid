// Package analyse says what the files of a media library are: films or
// episodes, the title each belongs to (its name and year as written, the
// ID tags in its names), seasons and episodes, versions of one title,
// extras, and subtitles, .nfo files and artwork beside their video.
//
// It reads the paths, and what the caller read of the files: what a
// video says of itself (Entry.Inside, see package probe) and an .nfo's
// content (Entry.Data). A file's own claim to be a film or an episode
// counts first, then its .nfo's, then the layout. A name the layout reads
// two ways ("Hunting Season 2 (2008)/": a film, or season 2 of "Hunting") keeps
// both readings, for matching to choose (Result.Ambiguous).
//
// No file is opened and no database asked. Analyse is a pure function:
// the same entries give the same result.
package analyse

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/C0PT3R/reelid/inside"
	"github.com/C0PT3R/reelid/sidecar"
)

// Entry is one file of a library: its path, relative to the library's
// folder and with "/" between names, and its size in bytes. Data is an
// .nfo file's content, for what it says (see NFO); nil for other files,
// and for an .nfo whose content isn't given (it is paired all the same).
// Inside is what a video says of itself, when it was probed; nil when
// it wasn't.
type Entry struct {
	Path   string
	Size   int64
	Data   []byte
	Inside *inside.File
}

// LibraryKind is what a library holds, from how its files are laid out.
type LibraryKind string

// The kinds of libraries.
const (
	Films  LibraryKind = "films"
	Series LibraryKind = "series"
	Mixed  LibraryKind = "mixed" // films and series, each a tenth or more of the titles
	Empty  LibraryKind = "empty" // no video
)

// TitleKind is what a title is: a film, or a series.
type TitleKind string

// The kinds of titles.
const (
	Film TitleKind = "film"
	Show TitleKind = "series"
)

// Result is what Analyse found in a library.
type Result struct {
	// Library is what the titles say the library holds, as first read.
	Library LibraryKind `json:"library"`
	// Titles are every title, as first read.
	Titles []*Title `json:"titles"`
	// Ambiguous are the files read more than one way, each with its
	// readings: the first is the one in Titles. Matching chooses (see
	// package match).
	Ambiguous []Readings `json:"ambiguous,omitempty"`
	// Unattached are subtitles, extras and .nfo files no video or title
	// could be found for.
	Unattached []string `json:"unattached,omitempty"`
	// Ignored are the other files: neither videos, subtitles nor .nfo
	// files, nor artwork paired with a title.
	Ignored []string `json:"ignored,omitempty"`
}

// Readings are the ways to read some files when their names allow more
// than one ("Hunting Season 2 (2008)/…" is the film "Hunting Season 2", or
// season 2 of "Hunting"): each reading is a set of titles over the same
// videos, one title mostly, several where a reading groups the files
// otherwise (two films, or one series of their two seasons).
type Readings [][]*Title

// Title is a film or a series, and its files.
type Title struct {
	Kind TitleKind `json:"kind"`
	// Name and Year are as the names write them ("" and 0 when unknown).
	Name string `json:"name"`
	Year int    `json:"year,omitempty"`
	IDs  IDs    `json:"ids"`
	// Folder is the title's own folder; "" for files loose in a folder of
	// several titles.
	Folder string `json:"folder,omitempty"`
	// Videos are a film's videos (several when there are versions or
	// parts), or a series' episodes.
	Videos []*Video `json:"videos"`
	Extras []*Video `json:"extras,omitempty"`
	// NFOs are the .nfo files of the title rather than of one video:
	// movie.nfo, tvshow.nfo, season.nfo, a release's notes.
	NFOs []NFO `json:"nfos,omitempty"`
	// Artwork is the title's artwork: posters, fanart, seasons' art.
	Artwork []Artwork `json:"artwork,omitempty"`
}

// Video is one video file.
type Video struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Season and Episodes are an episode's numbers; Season is -1 when no
	// name says it, and Episodes empty when no number was found. Films
	// have neither.
	Season   int   `json:"season"`
	Episodes []int `json:"episodes,omitempty"`
	// Absolute is an episode's number from the series' first, when its
	// file name writes it beside its season's ("0749 Show S18E03"); 0 when
	// it doesn't.
	Absolute int `json:"absolute,omitempty"`
	// Name is an episode's name as its file name writes it, after its
	// numbers ("Show.S01E02.The.Long.Night.1080p" is "The Long Night");
	// "" when it writes none.
	Name string `json:"name,omitempty"`
	// Part is which part of a film split in files this is ("cd2" is 2);
	// 0 for a whole film.
	Part int `json:"part,omitempty"`
	// Version is the label that tells this file from the title's other
	// versions, as written ("Bluray-2160p", "Director's Cut").
	Version string `json:"version,omitempty"`
	// Extra is the kind of extra this video is; "" for the title's own.
	Extra     ExtraKind  `json:"extra,omitempty"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
	// NFO is the .nfo named as the video ("<video>.nfo"); nil for none.
	NFO *NFO `json:"nfo,omitempty"`
	// Inside is what the video says of itself (Entry.Inside); nil when
	// it wasn't probed.
	Inside *inside.File `json:"inside,omitempty"`
}

// Versions groups a title's videos that are the same film, or the same
// episodes, in different versions: one group per film (or part), or per
// episode.
func (t *Title) Versions() [][]*Video {
	type item struct {
		season, part int
		episodes     string
	}
	var order []item
	groups := map[item][]*Video{}
	for _, v := range t.Videos {
		var it item
		if t.Kind == Show {
			it = item{season: v.Season, episodes: episodesKey(v.Episodes, v.Path)}
		} else {
			it = item{part: v.Part}
		}
		if _, ok := groups[it]; !ok {
			order = append(order, it)
		}
		groups[it] = append(groups[it], v)
	}
	out := make([][]*Video, 0, len(order))
	for _, it := range order {
		out = append(out, groups[it])
	}
	return out
}

// episodesKey tells episodes apart for Versions; a file without episode
// numbers stands alone.
func episodesKey(episodes []int, p string) string {
	if len(episodes) == 0 {
		return "?" + p
	}
	var b strings.Builder
	for _, e := range episodes {
		b.WriteString(strconv.Itoa(e))
		b.WriteByte(',')
	}
	return b.String()
}

// video is a video file while Analyse works on it.
type video struct {
	v        *Video
	dir      string   // the folder it is in
	fullBase string   // its file name without the extension
	base     string   // its file name without the extension, an extra's or a part's mark
	ctx      []string // the folders that tell its title: above an extras folder
	file     named    // what its file name says of the title
	own      named    // what its file name alone says, before a pack's name
	episode  bool     // whether it is an episode
	inSeason bool     // whether it is in a season folder
	marked   bool     // whether its file name writes an episode's numbers ("S01E02", "Episode 2")
	// packDir is the season pack's folder it is in, when that folder is
	// a season's only by a marker after a name ("Show.S01.1080p",
	// "Hunting Season 2 (2008)"), not "Season 1" or "S01"; "" otherwise.
	// packDirs are it and the season folders below it read so too (a
	// release's folder in it, "Hunting.Season.2.2008.1080p-GRP").
	packDir  string
	packDirs []string
	// titleAt is the index in ctx of the title's folder; -1 for none.
	// folder is what that folder's name says.
	titleAt int
	folder  named
	// releaseAt are the folders between the title's and the file, whose
	// names are read for IDs too (a release's folder).
	releaseAt []int
}

// The extensions of videos and subtitles.
var (
	videoExtensions = map[string]bool{
		"mkv": true, "mp4": true, "m4v": true, "avi": true, "mov": true, "wmv": true, "webm": true,
		"ts": true, "m2ts": true, "mts": true, "mpg": true, "mpeg": true, "flv": true, "ogv": true,
		"iso": true, "vob": true, "divx": true, "3gp": true, "rmvb": true,
	}
	subtitleExtensions = map[string]bool{
		"srt": true, "ass": true, "ssa": true, "sub": true, "idx": true, "vtt": true, "sup": true, "smi": true,
	}
)

// IsVideo says whether a file's name is a video's, by its extension:
// the files Analyse takes for videos, and the ones worth probing.
func IsVideo(name string) bool {
	return videoExtensions[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]
}

// VideoExtensions are the extensions IsVideo knows, sorted, without
// their dot.
func VideoExtensions() []string {
	return slices.Sorted(maps.Keys(videoExtensions))
}

// Analyse says what the files of one library are. Paths are relative to
// the library's folder; folders themselves need not be listed.
func Analyse(entries []Entry) Result {
	return classify(entries).analyse()
}

// input is a library's files by what they are.
type input struct {
	videos, subtitles, art []Entry
	nfos                   []NFO
	ignored                []string
}

// classify sorts the entries: videos, subtitles, .nfo files (read),
// artwork, and the rest.
func classify(entries []Entry) *input {
	in := &input{}
	for _, e := range entries {
		p := strings.TrimPrefix(path.Clean("/"+e.Path), "/")
		ext := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
		switch {
		case videoExtensions[ext]:
			in.videos = append(in.videos, Entry{Path: p, Size: e.Size, Inside: e.Inside})
		case subtitleExtensions[ext]:
			in.subtitles = append(in.subtitles, Entry{Path: p, Size: e.Size})
		case ext == "nfo":
			in.nfos = append(in.nfos, NFO{Path: p, NFO: sidecar.ParseNFO(e.Data)})
		case isArtwork(p):
			in.art = append(in.art, Entry{Path: p, Size: e.Size})
		default:
			in.ignored = append(in.ignored, p)
		}
	}
	return in
}

// pass is one reading of a library: what it found, and its videos.
type pass struct {
	res    Result
	videos []*video
}

// run reads the library once; plain are the folders read as titles'
// though their names read as season packs' (see readings.go).
func (in *input) run(plain map[string]bool) *pass {
	var res Result
	res.Ignored = slices.Clone(in.ignored)
	videos := make([]*video, 0, len(in.videos))
	for _, e := range in.videos {
		x := newVideo(e.Path, e.Size, plain)
		x.v.Inside = e.Inside
		videos = append(videos, x)
	}
	numberedRuns(videos)
	nfos := pairVideoNFOs(in.nfos, videos)

	findTitleFolders(videos)
	byKey := map[string]*Title{}
	var keys []string
	var extras []*video
	members := map[*Title][]*video{}
	for _, x := range videos {
		if x.v.Extra != "" {
			extras = append(extras, x)
			continue
		}
		key := titleKey(x)
		t, ok := byKey[key]
		if !ok {
			t = &Title{Kind: Film}
			byKey[key] = t
			keys = append(keys, key)
		}
		t.add(x)
		members[t] = append(members[t], x)
	}
	weighClaims(byKey, &keys, members)
	for t, xs := range members {
		t.nameByFiles(xs)
	}
	for _, x := range extras {
		t := extraTitle(x, byKey, &keys)
		if t == nil {
			res.Unattached = append(res.Unattached, x.v.Path)
			continue
		}
		t.Extras = append(t.Extras, x.v)
	}
	for _, k := range keys {
		if t := byKey[k]; len(t.Videos) > 0 || len(t.Extras) > 0 {
			res.Titles = append(res.Titles, t)
		}
	}
	res.Unattached = append(res.Unattached, attachSubtitles(in.subtitles, videos)...)
	unattached, ignored := attachSidecars(nfos, in.art, videos, res.Titles)
	res.Unattached = append(res.Unattached, unattached...)
	res.Ignored = append(res.Ignored, ignored...)
	weighTitleNFOs(res.Titles, videos)
	for _, t := range res.Titles {
		t.settle()
	}
	res.Library = libraryKind(res.Titles)
	sortTitles(res.Titles)
	slices.Sort(res.Unattached)
	slices.Sort(res.Ignored)
	return &pass{res: res, videos: videos}
}

// sortTitles puts titles in order: by folder, name, year, first file.
func sortTitles(titles []*Title) {
	slices.SortFunc(titles, func(a, b *Title) int {
		return cmp.Or(strings.Compare(a.Folder, b.Folder), strings.Compare(a.Name, b.Name), cmp.Compare(a.Year, b.Year), strings.Compare(firstPath(a), firstPath(b)))
	})
}

func firstPath(t *Title) string {
	if len(t.Videos) > 0 {
		return t.Videos[0].Path
	}
	if len(t.Extras) > 0 {
		return t.Extras[0].Path
	}
	return ""
}

// newVideo reads what a video's own path says: whether it is an extra,
// a part, an episode, and what its file name says of the title. plain
// are the folders read as titles' though their names read as season
// packs'.
func newVideo(p string, size int64, plain map[string]bool) *video {
	dir, name := path.Split(p)
	dir = strings.TrimSuffix(dir, "/")
	var dirs []string
	if dir != "" {
		dirs = strings.Split(dir, "/")
	}
	base := strings.TrimSuffix(name, path.Ext(name))
	x := &video{v: &Video{Path: p, Size: size, Season: -1}, dir: dir, fullBase: base, ctx: dirs, titleAt: -1}
	isPlain := func(k int) bool { return plain[strings.Join(dirs[:k+1], "/")] }
	// isSeason is the season folder k stands for; nameAt what its name
	// says: a plain folder's whole, a season pack's marker included.
	isSeason := func(k int) (int, bool) {
		if isPlain(k) {
			return 0, false
		}
		return seasonFolder(dirs[k])
	}
	nameAt := func(k int) named { return parseNameAs(dirs[k], !isPlain(k)) }
	underPlain := false
	for k := range dirs {
		underPlain = underPlain || isPlain(k)
	}

	// An extras folder, but not one right in the library's folder: there,
	// "Shorts" is a collection of films.
	for i := 1; i < len(dirs); i++ {
		if kind, ok := extraFolder(dirs[i]); ok {
			x.v.Extra, x.ctx = kind, dirs[:i]
			break
		}
	}
	if x.v.Extra == "" {
		// A suffix, but not an episode's name: "Show - S01E05 - Interview".
		if kind, before, ok := extraName(base); ok {
			if _, episode := findEpisode(base, false); !episode {
				x.v.Extra, base = kind, before
			}
		}
	}
	if x.v.Extra == "" {
		x.v.Part, base = partOf(base)
	}
	x.base = base
	_, x.marked = findEpisode(base, false)

	// Season folders, below the title's: the deepest one says the season.
	// Folders below it are a release's ("Show.S01E02.1080p-GROUP"); their
	// names are read for IDs.
	j := len(x.ctx) - 1
	for k := j; k >= 0; k-- {
		if _, ok := isSeason(k); ok {
			for i := k + 1; i <= j; i++ {
				x.releaseAt = append(x.releaseAt, i)
			}
			j = k
			break
		}
	}
	if len(x.releaseAt) == 0 {
		// Without a season folder, folders of one episode's release (one
		// in another: "Show.S01E02.1080p-GRP--copy/Show.S01E02.1080p-GRP").
		for j >= 0 {
			if _, ep := findEpisode(x.ctx[j], false); !ep {
				break
			}
			x.releaseAt = append(x.releaseAt, j)
			j--
		}
	}
	inSeason := false
	var packs []string
	for j >= 0 {
		n, ok := isSeason(j)
		if !ok {
			break
		}
		if !inSeason {
			x.v.Season = n
		}
		inSeason = true
		if packOnly(x.ctx[j]) {
			packs = append(packs, strings.Join(x.ctx[:j+1], "/"))
		}
		j--
	}
	x.inSeason = inSeason
	if inSeason && packOnly(x.ctx[j+1]) {
		x.packDir = strings.Join(x.ctx[:j+2], "/")
		x.packDirs = packs
	}
	// A named season pack ("Show.S01.1080p-GRP") that the folder above
	// doesn't name (a downloads folder) has no title folder: its files
	// are the title's by the pack's name.
	pack := ""
	if inSeason {
		if name := packName(x.ctx[j+1]); name != "" && (j < 0 || !sameTitle(parseName(name), nameAt(j))) {
			pack = x.ctx[j+1]
		}
	}

	m, ok := findEpisode(base, inSeason)
	if !ok && inSeason {
		// "Show 783 MULTI Name": a number right after the show's name, as
		// its season's folder names it.
		m, ok = afterName(base, x.ctx[j+1])
		if !ok && j >= 0 {
			m, ok = afterName(base, x.ctx[j])
		}
	}
	if ok && x.v.Extra == "" {
		x.episode = true
		if m.season >= 0 {
			x.v.Season = m.season
		}
		x.v.Episodes = m.episodes
		x.file = parseName(base[:m.start])
		tail := base[m.end:]
		x.v.Version = strings.Trim(tail[releaseStart(tail):], " -._()[]")
		x.v.Name = episodeName(tail)
		if m.season >= 0 {
			x.v.Absolute = leadingAbsolute(base[:m.start])
		}
		// "Show (2018) - S01E01": the show's year is before the numbers,
		// but IDs may be anywhere.
		x.file.ids = x.file.ids.or(parseName(base).ids)
	} else {
		// A season pack's marker ends the name only in a season's folder:
		// a film's file elsewhere is read whole ("Hunting Season 2 (2008)").
		x.episode = inSeason && x.v.Extra == ""
		x.file = parseNameAs(base, inSeason && !underPlain)
		if x.v.Extra == "" {
			x.v.Version = x.file.rest
		}
	}

	// The title's folder: the first one above the season folders, or
	// above a release's folder of the same title ("Quiet Harbor (1995)/Quiet.Harbor.1995.
	// 1080p.BluRay-GROUP/…").
	t := j
	for t >= 1 {
		if _, season := isSeason(t - 1); season {
			break
		}
		here := x.ctx[t]
		if releaseStart(here) == len(here) || !sameTitle(nameAt(t), nameAt(t-1)) {
			break
		}
		x.releaseAt = append(x.releaseAt, t)
		t--
	}
	x.titleAt = t
	if t >= 0 {
		x.folder = nameAt(t)
	}
	x.own = x.file
	if pack != "" {
		x.titleAt, x.releaseAt = -1, nil
		// The pack's name: its files' may hold numbers the name can't be
		// told from ("0747 Show S18E01", "Show 783 Episode"); their year
		// when the pack has none.
		n := parseName(pack)
		if n.year == 0 && sameTitle(x.file, n) {
			n.year = x.file.year
		}
		x.file.name, x.file.year = n.name, n.year
		x.file.ids = x.file.ids.or(n.ids)
	}
	return x
}

// findTitleFolders drops the title folders that hold several titles: a
// folder whose videos' names disagree is a collection ("Films/Action/"),
// and its videos are each their own title. A folder above season folders
// is a series' whatever its files say.
func findTitleFolders(videos []*video) {
	byFolder := map[string][]*video{}
	for _, x := range videos {
		if x.titleAt >= 0 && x.v.Extra == "" && !x.inSeason {
			f := strings.Join(x.ctx[:x.titleAt+1], "/")
			byFolder[f] = append(byFolder[f], x)
		}
	}
	// Above season folders, a folder is a series' whatever its files
	// say; unless its episodes, named with their numbers, name several
	// series, each in two files or more (a downloads folder holding
	// "S01/Show.S01E01…" and "S01/Other.S01E01…").
	inSeason := map[string][]*video{}
	for _, x := range videos {
		if x.titleAt >= 0 && x.v.Extra == "" && x.inSeason && len(x.v.Episodes) > 0 && Key(x.own.name) != "" {
			f := strings.Join(x.ctx[:x.titleAt+1], "/")
			inSeason[f] = append(inSeason[f], x)
		}
	}
	for _, xs := range inSeason {
		var shows []named
		counts := map[int]int{}
		for _, x := range xs {
			i := slices.IndexFunc(shows, func(n named) bool { return sameTitle(n, x.own) })
			if i < 0 {
				shows = append(shows, x.own)
				i = len(shows) - 1
			}
			counts[i]++
		}
		several := 0
		for _, n := range counts {
			if n >= 2 {
				several++
			}
		}
		if several < 2 {
			continue
		}
		for _, x := range xs {
			x.titleAt, x.releaseAt = -1, nil
			x.file = x.own
		}
	}
	for _, xs := range byFolder {
		var kinds []named
		for _, x := range xs {
			if Key(x.file.name) == "" {
				continue
			}
			if !slices.ContainsFunc(kinds, func(n named) bool { return sameTitle(n, x.file) }) {
				kinds = append(kinds, x.file)
			}
			if len(kinds) > 1 {
				break
			}
		}
		if len(kinds) <= 1 {
			continue
		}
		for _, x := range xs {
			x.titleAt, x.releaseAt = -1, nil
		}
	}
}

// titleKey is what tells a video's title from others: its folder, or for
// a loose file, the kind, name and year its file name says.
func titleKey(x *video) string {
	if x.titleAt >= 0 {
		return "d:" + strings.Join(x.ctx[:x.titleAt+1], "/")
	}
	if Key(x.file.name) == "" {
		return "p:" + x.v.Path
	}
	kind := "f"
	if x.episode {
		kind = "s"
	}
	return "n:" + kind + ":" + Key(x.file.name) + ":" + strconv.Itoa(x.file.year)
}

// add puts a video in its title, taking what its names say of the title
// where the title doesn't know yet.
func (t *Title) add(x *video) {
	if x.episode {
		t.Kind = Show
	}
	n := x.file
	if x.titleAt >= 0 {
		t.Folder = strings.Join(x.ctx[:x.titleAt+1], "/")
		folder := x.folder
		if folder.name != "" {
			n.name = folder.name
		}
		if folder.year != 0 {
			n.year = folder.year
		}
		ids := folder.ids
		for _, i := range x.releaseAt {
			ids = ids.or(parseName(x.ctx[i]).ids)
		}
		n.ids = ids.or(n.ids)
	}
	if t.Name == "" {
		t.Name = n.name
	}
	if t.Year == 0 {
		t.Year = n.year
	}
	t.IDs = t.IDs.or(n.ids)
	t.Videos = append(t.Videos, x.v)
}

// nameByFiles names a series by its files when its folder (or pack)
// names it otherwise and says nothing more (no year, no ID): episodes
// all named alike, in a folder named as downloads are ("complete",
// "Show 01 MULTi" for "Show - S01E01").
func (t *Title) nameByFiles(xs []*video) {
	if t.Kind != Show {
		return
	}
	// What the folder (or else the title) says beside its name.
	says := named{year: t.Year, ids: t.IDs}
	if t.Folder != "" {
		says = parseName(path.Base(t.Folder))
	}
	if says.year != 0 || !says.ids.Empty() {
		return
	}
	var own named
	n := 0
	for _, x := range xs {
		if Key(x.own.name) == "" {
			continue
		}
		if n > 0 && !sameTitle(own, x.own) {
			return // the files disagree: the folder's name stays
		}
		if n == 0 || len(x.own.name) < len(own.name) {
			own = x.own
		}
		n++
	}
	if n < 2 || n*2 < len(xs) || sameTitle(own, named{name: t.Name}) || !own.ids.Empty() {
		return
	}
	t.Name = own.name
	if own.year != 0 {
		t.Year = own.year
	}
}

// extraTitle finds the title an extra belongs to, or makes one for its
// folder; nil when there is none.
func extraTitle(x *video, byKey map[string]*Title, keys *[]string) *Title {
	if x.titleAt >= 0 {
		key := "d:" + strings.Join(x.ctx[:x.titleAt+1], "/")
		if t, ok := byKey[key]; ok {
			return t
		}
	}
	if k := Key(x.file.name); k != "" {
		for _, kind := range []string{"f", "s"} {
			if t, ok := byKey["n:"+kind+":"+k+":"+strconv.Itoa(x.file.year)]; ok {
				return t
			}
		}
	}
	if x.titleAt < 0 {
		return nil
	}
	// Extras alone in a title's folder: the title is still there.
	key := "d:" + strings.Join(x.ctx[:x.titleAt+1], "/")
	folder := x.folder
	t := &Title{Kind: Film, Name: folder.name, Year: folder.year, IDs: folder.ids, Folder: key[2:]}
	if x.v.Season >= 0 {
		t.Kind = Show
	}
	byKey[key] = t
	*keys = append(*keys, key)
	return t
}

// settle finishes a title: a series' videos are all episodes, and videos
// and extras go in order.
func (t *Title) settle() {
	if t.Kind == Film {
		for _, v := range t.Videos {
			v.Season, v.Episodes = 0, nil
		}
	}
	for _, v := range t.Extras {
		if t.Kind == Film {
			v.Season = 0
		}
	}
	slices.SortFunc(t.Videos, func(a, b *Video) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), slices.Compare(a.Episodes, b.Episodes), cmp.Compare(a.Part, b.Part), strings.Compare(a.Path, b.Path))
	})
	slices.SortFunc(t.Extras, func(a, b *Video) int { return strings.Compare(a.Path, b.Path) })
}

// libraryKind says what a library holds from its titles: series when
// most are, films when most are, mixed when each is a tenth or more.
func libraryKind(titles []*Title) LibraryKind {
	films, series := 0, 0
	for _, t := range titles {
		if len(t.Videos) == 0 {
			continue
		}
		if t.Kind == Show {
			series++
		} else {
			films++
		}
	}
	switch total := films + series; {
	case total == 0:
		return Empty
	case films*10 >= total && series*10 >= total:
		return Mixed
	case series > films:
		return Series
	default:
		return Films
	}
}

// subtitleFolders are the folders of a video's subtitles, by their Key.
var subtitleFolders = map[string]bool{"subs": true, "sub": true, "subtitles": true, "subtitle": true, "soustitres": true, "sous titres": true}

// attachSubtitles puts each subtitle with its video: the one in its
// folder whose name starts its name ("Quiet Harbor (1995).en.srt" goes with
// "Quiet Harbor (1995).mkv"), else the video of a subtitle folder's parent
// ("Subs/"), else the only video of its folder. It gives the subtitles
// with no video.
func attachSubtitles(subtitles []Entry, videos []*video) []string {
	byDir := map[string][]*video{}
	for _, x := range videos {
		byDir[x.dir] = append(byDir[x.dir], x)
	}
	var unattached []string
	for _, s := range subtitles {
		dir, name := path.Split(s.Path)
		dir = strings.TrimSuffix(dir, "/")
		base := strings.TrimSuffix(name, path.Ext(name))
		x, tail := byPrefix(byDir[dir], base)
		if x == nil {
			// "Subs/2_English.srt", "Subs/<video's name>/2_English.srt".
			parent, last := path.Split(dir)
			parent = strings.TrimSuffix(parent, "/")
			if subtitleFolders[Key(last)] {
				x, tail = byPrefix(byDir[parent], base)
				if x == nil {
					x, tail = only(byDir[parent]), base
				}
			} else if grand, folder := path.Split(parent); subtitleFolders[Key(folder)] {
				x, _ = byPrefix(byDir[strings.TrimSuffix(grand, "/")], last)
				tail = base
			}
		}
		if x == nil {
			x, tail = only(byDir[dir]), lastWords(base, 3)
		}
		if x == nil {
			unattached = append(unattached, s.Path)
			continue
		}
		sub := subtitleTags(tail)
		sub.Path = s.Path
		x.v.Subtitles = append(x.v.Subtitles, sub)
	}
	return unattached
}

// byPrefix finds the video whose name starts base, the longest one, and
// what follows it in base.
func byPrefix(videos []*video, base string) (*video, string) {
	var best *video
	for _, x := range videos {
		if len(base) > len(x.fullBase) && strings.HasPrefix(base, x.fullBase) && strings.ContainsRune(". _-[", rune(base[len(x.fullBase)])) || base == x.fullBase {
			if best == nil || len(x.fullBase) > len(best.fullBase) {
				best = x
			}
		}
	}
	if best == nil {
		return nil, ""
	}
	return best, base[len(best.fullBase):]
}

// only is the one video of a folder that isn't an extra; nil when there
// are none or several.
func only(videos []*video) *video {
	var one *video
	for _, x := range videos {
		if x.v.Extra != "" {
			continue
		}
		if one != nil {
			return nil
		}
		one = x
	}
	return one
}

// lastWords is the last n dot-separated words of s: where a subtitle's
// tags are when its name isn't its video's.
func lastWords(s string, n int) string {
	words := strings.Split(s, ".")
	if len(words) > n {
		words = words[len(words)-n:]
	}
	return strings.Join(words, ".")
}
