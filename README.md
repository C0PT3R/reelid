# reelid

reelid tells you what the video files of a media library are: which film
or which episode each one is, with its TMDB ID.

It looks at the file first: what the video says about itself (its tags,
its length, an ID it carries), when reelid can probe it with your
ffmpeg. Then its `.nfo`, then its folder and file names. Names, folders
and even ID tags can be wrong, so each is weighed rather than trusted,
and where they disagree the match is left to check. It's a Go library
with a small command-line tool, AGPL-3.0-licensed, and independent of
any media server.

## What it finds

For each video:

- **film or episode**, and the **title** it belongs to, with its **TMDB ID**
  and how sure the match is: `sure`, or `to check` with the other
  candidates and why (closed codes such as `close`, `year-off`,
  `runtime-off`, for you to word in your own language);
- for an episode, **which of TMDB's episodes it is**: their TMDB IDs, its
  identity whatever the order it's shown in, multi-episode files included,
  even when the file is numbered another way (absolute numbers, a DVD
  order, a season split differently, a double episode counted twice) or
  names its episode where its numbers say otherwise; and, for
  convenience, the season and episode numbers in TMDB's default order;
- **versions** of one title (`2160p`, `Director's Cut`), **parts** (`cd1`),
  **extras** (trailers, featurettes…) and **subtitles** with their language.

It copes with release names (`Name.2002.1080p.BluRay.x264-GRP`), season
packs, download folders, missing years, titles in another language, and
names that read two ways (`Name Season 2 (2008)`: a film, or a series'
second season?), which it reads both ways and lets the files and TMDB
decide. It uses ID tags when they're there, in the names
(`[tmdbid-4821]`, `{tmdb-4821}`, `[imdbid-tt7654321]`), in the files'
own tags, and in `.nfo` files; an ID whose kind isn't said is tried as a
film and as a series.

## How well it does

Measured on a real downloads folder of 17,312 videos (films and series,
release names as downloaded), against the library they were filed into:

|                                         | reelid | Jellyfin 12.2's matching* |
|-----------------------------------------|-------:|--------------------------:|
| films identified                        | 98.8%  | 98.0% |
| episodes identified                     | 99.2%  | 84.9% |
| series identified                       | 98.5%  | 92.3% |
| episodes placed right (series + number) | 98.7%  | 80.7% |

Matches marked `sure` were wrong 0.15% of the time.

\* A re-creation of Jellyfin's rules run on the same files with the same
TMDB answers, not Jellyfin itself. How the measuring works:
[docs/evaluation.md](docs/evaluation.md).

## Try it

You need Go; to probe the files, ffmpeg (ffprobe beside it); to match
titles, a TMDB API read access token in a file.

```sh
go install github.com/C0PT3R/reelid/cmd/analyse@latest

# list a library: type, size, path
find /media/films -printf "%y\t%s\t%p\n" > films.tsv

# what the paths and the .nfo files say (no network)
analyse -root /media/films -summary films.tsv

# the files probed first, then matched to TMDB
analyse -root /media/films -ffmpeg /usr/bin/ffmpeg \
        -tmdb-token ~/.config/tmdb-token -tmdb-cache ~/.cache/reelid-tmdb films.tsv
```

It prints JSON: every title, its files, what each file says of itself,
and its match. `.nfo` files are read where the listing's paths are found
under `-root`; with `-ffmpeg`, every video is probed (four at a time, at
a low priority). `-probes` takes probes made elsewhere instead.

## Use it from Go

```go
entries := []analyse.Entry{{Path: "Heat (1995)/Heat.1995.1080p.mkv", Size: 9_400_000_000}}
var p probe.Prober // ffprobe from PATH
if r, err := p.Probe(ctx, "/media/films/"+entries[0].Path); err == nil {
	entries[0].Inside = &r.File // what the file says of itself
}
res := analyse.Analyse(entries) // no network

client := tmdb.NewClient(token, cacheDir, 10) // at most 10 requests a second
for _, t := range res.Titles {
	m, err := match.Match(ctx, client, match.QueryOf(t))
	if err == nil && m.Best != nil {
		fmt.Println(t.Name, "→ TMDB", m.Best.ID, m.Confidence)
	}
}
```

- `analyse`: film or episode, title, season and episode, versions,
  extras and subtitles, from what each file says (`Entry.Inside`), then
  its .nfo (`Entry.Data`), then the paths. A pure function: nothing
  opened, nothing asked. Names read two ways keep both readings
  (`Result.Ambiguous`).
- `match`: the TMDB match (`Match`, with what the files say, each
  source's IDs, and a caller's `Hint`), the reading
  that fits best (`Pick`), which TMDB episodes each video is (`Places`:
  their IDs, and their place in TMDB's default order).
- `tmdb`: TMDB's API behind a disk cache and a rate limit.
- `probe`: running ffprobe on a file, safely (the type sniffed first,
  one run, bounded); `inside`: reading ffprobe's JSON.
- `sidecar`: reading .nfo files and artwork names.

reelid has no TMDB key of its own. Pass yours to `tmdb.NewClient`, or
implement `tmdb.Source` (six methods: search, details, season, find by
IMDb ID, episode orders, an order's seasons) over your own TMDB client,
so your key, cache and pace toward TMDB stay in one place.

How each step decides: [docs/how-it-works.md](docs/how-it-works.md).

## Being kind to TMDB

TMDB is a free service. reelid keeps every answer in a cache on disk, so
a request is made once ever, spaces its requests (10 a second by default,
`-rate`), and waits as long as TMDB asks when it's told to slow down. The
token is only sent in the requests' header. The cache holds the names you
searched for, so keep it private.

## How it's made

reelid's maintainer defines its product vision, architecture, security model and engineering rules, and retains authority over design decisions. Claude (Anthropic's AI) writes most of the code within those rules. Claude's commits carry a `Co-Authored-By: Claude` trailer. The code is checked by its unit tests and the evaluator above. It hasn't had an independent security review yet.

## License

Copyright © 2026 C0PT3R. Licensed under the [GNU Affero General Public License, version 3](LICENSE) only (AGPL-3.0-only).
