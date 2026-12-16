// Command analyse says what the files of a library are, from a listing of
// its paths. The listing is a TSV of type, size and path, one file per
// line, as find writes it:
//
//	find /media/films -printf "%y\t%s\t%p\n" > films.tsv
//	analyse -root /media/films films.tsv
//
// It prints the analysis as JSON, or a summary with -summary. The .nfo
// files the listing names are read where they are found under the root.
// With -ffmpeg, each video is probed too, and what it says of itself
// counts first; -probes gives probes made elsewhere instead (paths as
// the listing's). With -tmdb-token and -tmdb-cache, each title is also
// matched to TMDB.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/C0PT3R/reelid/analyse"
	"github.com/C0PT3R/reelid/inside"
	"github.com/C0PT3R/reelid/match"
	"github.com/C0PT3R/reelid/probe"
	"github.com/C0PT3R/reelid/tmdb"
)

func main() {
	root := flag.String("root", "", "the library's folder (default: the folder all paths share)")
	summary := flag.Bool("summary", false, "print counts instead of the JSON")
	tokenFile := flag.String("tmdb-token", os.Getenv("TMDB_TOKEN_FILE"), "match the titles to TMDB, with the API read access token in this file (default $TMDB_TOKEN_FILE; none: no matching)")
	cache := flag.String("tmdb-cache", "", "the folder of TMDB's cached answers (needed for matching)")
	rate := flag.Float64("rate", 10, "at most this many requests to TMDB a second")
	ffmpeg := flag.String("ffmpeg", "", "probe each video under the root, with the ffprobe beside this ffmpeg (or this ffprobe)")
	probes := flag.String("probes", "", "what the videos say of themselves, probed elsewhere: a file of JSON lines {path, probe: ffprobe's JSON} (gzipped if .gz), paths as the listing's")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: analyse [-root folder] [-ffmpeg path] [-summary] [listing.tsv]")
		flag.PrintDefaults()
	}
	flag.Parse()

	in := io.Reader(os.Stdin)
	if flag.NArg() > 0 {
		f, err := os.Open(flag.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		in = f
	}
	entries, err := ReadListing(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	entries, dir := relative(entries, *root)
	readNFOs(entries, dir)
	if *probes != "" {
		if err := addProbes(entries, *probes, *root); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *ffmpeg != "" {
		if err := probeVideos(entries, dir, *ffmpeg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	res := analyse.Analyse(entries)
	var matches []matched
	if *tokenFile != "" {
		if matches, err = matchTitles(res, *tokenFile, *cache, *rate); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	if *summary {
		printSummary(res)
		return
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	var doc any = res
	if matches != nil {
		doc = struct {
			analyse.Result
			Matches []matched `json:"matches"`
		}{res, matches}
	}
	if err := out.Encode(doc); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// ReadListing reads a TSV of "type\tsize\tpath" lines and keeps the files
// (type "f"); folders and links are left out.
func ReadListing(r io.Reader) ([]analyse.Entry, error) {
	var entries []analyse.Entry
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for line := 1; sc.Scan(); line++ {
		fields := strings.SplitN(sc.Text(), "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("line %d: want type, size and path separated by tabs", line)
		}
		if fields[0] != "f" {
			continue
		}
		size, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: size: %w", line, err)
		}
		entries = append(entries, analyse.Entry{Path: fields[2], Size: size})
	}
	return entries, sc.Err()
}

// relative makes the paths relative to root, or to the folder they all
// share when root is "", and says which folder that is.
func relative(entries []analyse.Entry, root string) ([]analyse.Entry, string) {
	if root == "" {
		root = sharedFolder(entries)
	}
	root = strings.TrimSuffix(path.Clean(root), "/") + "/"
	if root == "./" {
		return entries, "."
	}
	var out []analyse.Entry
	for _, e := range entries {
		if p, ok := strings.CutPrefix(e.Path, root); ok {
			e.Path = p
			out = append(out, e)
		}
	}
	return out, root
}

// sharedFolder is the longest folder every entry is in.
func sharedFolder(entries []analyse.Entry) string {
	if len(entries) == 0 {
		return ""
	}
	shared := strings.Split(path.Dir(entries[0].Path), "/")
	for _, e := range entries[1:] {
		parts := strings.Split(path.Dir(e.Path), "/")
		n := 0
		for n < len(shared) && n < len(parts) && shared[n] == parts[n] {
			n++
		}
		shared = shared[:n]
	}
	return strings.Join(shared, "/")
}

// addProbes gives each video what its probe says, by its path as the
// analysis writes it (relative to the root), or as the listing did.
func addProbes(entries []analyse.Entry, probesFile, root string) error {
	probes, err := inside.ReadProbes(probesFile)
	if err != nil {
		return err
	}
	for i, e := range entries {
		f, ok := probes[e.Path]
		if !ok && root != "" {
			f, ok = probes[strings.TrimSuffix(root, "/")+"/"+e.Path]
		}
		if ok {
			entries[i].Inside = &f
		}
	}
	return nil
}

// maxNFO bounds an .nfo file's size: one larger is left unread.
const maxNFO = 1 << 20

// readNFOs reads the .nfo files the listing names, where they are found
// under dir (a listing made elsewhere finds none), regular files only.
func readNFOs(entries []analyse.Entry, dir string) {
	read, missing := 0, 0
	for i, e := range entries {
		if !strings.EqualFold(path.Ext(e.Path), ".nfo") {
			continue
		}
		data, err := readSmall(filepath.Join(dir, filepath.FromSlash(e.Path)))
		if err != nil {
			missing++
			continue
		}
		entries[i].Data = data
		read++
	}
	if read+missing > 0 {
		fmt.Fprintf(os.Stderr, ".nfo files: %d read, %d not found or unreadable\n", read, missing)
	}
}

// readSmall reads a regular file of at most maxNFO bytes.
func readSmall(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxNFO {
		return nil, fmt.Errorf("not a small regular file")
	}
	return io.ReadAll(io.LimitReader(f, maxNFO))
}

// probers is how many videos are probed at once.
const probers = 4

// probeVideos probes the videos under dir that no -probes line gave,
// with ffprobe found from ffmpeg (see probe.Find), each child at a low
// priority. A video that can't be probed keeps its paths' evidence; the
// failures are counted, by kind, never named.
func probeVideos(entries []analyse.Entry, dir, ffmpeg string) error {
	ffprobe, err := probe.Find(ffmpeg)
	if err != nil {
		return err
	}
	p := &probe.Prober{FFprobe: ffprobe, Nice: 10}
	ctx := context.Background()
	todo := make(chan int)
	var mu sync.Mutex
	probed, failed := 0, map[string]int{}
	var wg sync.WaitGroup
	for range probers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range todo {
				r, err := p.Probe(ctx, filepath.Join(dir, filepath.FromSlash(entries[i].Path)))
				mu.Lock()
				if err != nil {
					failed[failure(err)]++
				} else {
					f := r.File
					entries[i].Inside = &f
					probed++
				}
				mu.Unlock()
			}
		}()
	}
	for i, e := range entries {
		if e.Inside == nil && analyse.IsVideo(e.Path) {
			todo <- i
		}
	}
	close(todo)
	wg.Wait()
	fmt.Fprintf(os.Stderr, "probed: %d videos", probed)
	for _, k := range []string{"not found", "not a regular file", "unknown type", "ffprobe failed", "no streams", "other"} {
		if failed[k] > 0 {
			fmt.Fprintf(os.Stderr, ", %d %s", failed[k], k)
		}
	}
	fmt.Fprintln(os.Stderr)
	return nil
}

// failure is the kind of a probe's error.
func failure(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "not found"
	case errors.Is(err, probe.ErrNotRegular):
		return "not a regular file"
	case errors.Is(err, probe.ErrUnknownType):
		return "unknown type"
	case errors.Is(err, probe.ErrProbe):
		return "ffprobe failed"
	case errors.Is(err, probe.ErrNoStreams):
		return "no streams"
	}
	return "other"
}

// matched is a title's TMDB match, by the title's folder (or first file);
// for a series, where its episodes are in TMDB's order, by path. Reading
// says, for files read more than one way, which reading won
// (Result.Ambiguous; 0 is the one in titles).
type matched struct {
	Title   string `json:"title"`
	Reading int    `json:"reading,omitempty"`
	match.Result
	Places map[string]match.Place `json:"places,omitempty"`
}

// matchTitles matches each title found to TMDB, through a cache. Files
// read more than one way are matched in each reading, and the reading
// that fits best is kept.
func matchTitles(res analyse.Result, tokenFile, cache string, rate float64) ([]matched, error) {
	if cache == "" {
		return nil, fmt.Errorf("-tmdb-cache: say where TMDB's answers are kept")
	}
	token, err := tmdb.ReadToken(tokenFile)
	if err != nil {
		return nil, err
	}
	client := tmdb.NewClient(token, cache, rate)
	ctx := context.Background()
	results := map[*analyse.Title]match.Result{}
	// The titles read otherwise: in their place, the reading that won.
	instead := map[*analyse.Title][]*analyse.Title{}
	reading := map[*analyse.Title]int{}
	for _, rs := range res.Ambiguous {
		all := make([][]match.Result, len(rs))
		for i, titles := range rs {
			for _, t := range titles {
				r, err := match.Match(ctx, client, match.QueryOf(t))
				if err != nil {
					return nil, err
				}
				all[i] = append(all[i], r)
				results[t] = r
			}
		}
		won := match.Pick(rs, all)
		for _, t := range rs[0] {
			instead[t] = nil
		}
		instead[rs[0][0]] = rs[won]
		for _, t := range rs[won] {
			reading[t] = won
		}
	}
	out := make([]matched, 0, len(res.Titles))
	for _, first := range res.Titles {
		titles := []*analyse.Title{first}
		if in, ok := instead[first]; ok {
			titles = in
		}
		for _, t := range titles {
			r, done := results[t]
			if !done {
				if r, err = match.Match(ctx, client, match.QueryOf(t)); err != nil {
					return nil, err
				}
			}
			where := t.Folder
			if where == "" && len(t.Videos) > 0 {
				where = t.Videos[0].Path
			}
			m := matched{Title: where, Reading: reading[t], Result: r}
			if r.Best != nil && r.Best.Kind == tmdb.TV && t.Kind == analyse.Show {
				if m.Places, err = match.Places(ctx, client, t, r.Best.ID); err != nil {
					return nil, err
				}
			}
			out = append(out, m)
		}
	}
	fmt.Fprintf(os.Stderr, "TMDB: %d requests made, %d answers from the cache\n", client.Requests(), client.Hits())
	return out, nil
}

func printSummary(res analyse.Result) {
	films, series, episodes, extras, subtitles, versions := 0, 0, 0, 0, 0, 0
	for _, t := range res.Titles {
		if t.Kind == analyse.Show {
			series++
			episodes += len(t.Videos)
		} else {
			films++
		}
		extras += len(t.Extras)
		for _, v := range t.Videos {
			subtitles += len(v.Subtitles)
		}
		for _, group := range t.Versions() {
			if len(group) > 1 {
				versions += len(group) - 1
			}
		}
	}
	fmt.Printf("library:    %s\n", res.Library)
	fmt.Printf("films:      %d\n", films)
	fmt.Printf("series:     %d (%d episode files)\n", series, episodes)
	fmt.Printf("versions:   %d extra versions\n", versions)
	fmt.Printf("extras:     %d\n", extras)
	fmt.Printf("subtitles:  %d attached, %d unattached files\n", subtitles, len(res.Unattached))
	fmt.Printf("ignored:    %d\n", len(res.Ignored))
	fmt.Printf("read twice: %d sets of files\n", len(res.Ambiguous))
}
