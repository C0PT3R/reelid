package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Runs where what the paths say is wrong rather than missing: ID tags
// naming another title (of the same kind, or of the other one), a video
// in another title's folder (a film in a series' folder, an episode in a
// film's), and names that read like something else ("Hunting Season 2"
// reads like a season). Their choices are made once per key, by a hash
// that doesn't depend on the run, so every run moves the same files and
// gives the same wrong tags.

// fixed picks one of n ways for a key, the same in every run.
func fixed(key string, n int) int { return style{name: "wrong"}.pick(key, n) }

// misleadingName are names that read as more than a name: a season, an
// episode or a part in them, a number or a Roman numeral ending them
// (a sequel's, or an episode's?), an acronym written with dots.
var misleadingName = regexp.MustCompile(`(?i)\b(?:season|saison|series|episode|chapter|part|vol|volume|S\d+|E\d+|\d+x\d+|cd\d)\b|\b(?:\d{1,3}|ii|iii|iv|vi)$|\b(?:[a-z]\.){2,}`)

// prepareWrong chooses, for each key title, the wrong ID tags it gets in
// the runs that alter them, and whether one of its videos goes into
// another title's folder (one title in ten), and which.
func prepareWrong(c *corpus) {
	tagged := map[string][]*title{}
	withVideos := map[string][]*title{}
	for _, t := range c.titles {
		if len(t.videos) == 0 {
			continue
		}
		withVideos[t.lib] = append(withVideos[t.lib], t)
		if t.idKind == "tmdbid" {
			tagged[t.lib] = append(tagged[t.lib], t)
		}
	}
	other := map[string]string{"Films": "Series", "Series": "Films"}
	for _, t := range c.titles {
		t.misleading = misleadingName.MatchString(strings.TrimSpace(t.name))
		if len(t.videos) == 0 {
			continue
		}
		tkey := strconv.Itoa(t.index)
		if t.idKind == "tmdbid" {
			if o := pickOther(tagged[t.lib], t, tkey+"wrongid"); o != nil {
				t.wrongID = o.id
			}
			if o := pickOther(tagged[other[t.lib]], t, tkey+"otherkind"); o != nil {
				t.otherKindID = o.id
			}
		}
		if fixed(tkey+"moved", 10) == 0 {
			if h := pickOther(withVideos[other[t.lib]], t, tkey+"host"); h != nil {
				t.host = h
				t.moved = t.videos[fixed(tkey+"movedvideo", len(t.videos))]
				h.hosted = true
			}
		}
	}
}

// pickOther picks one of list by a hash of key: not t, nor a title with
// t's ID.
func pickOther(list []*title, t *title, key string) *title {
	if len(list) == 0 {
		return nil
	}
	start := fixed(key, len(list))
	for i := range list {
		o := list[(start+i)%len(list)]
		if o != t && (o.id == "" || o.id != t.id) {
			return o
		}
	}
	return nil
}

// tagID is the ID a title's folder is tagged with: its own, or with the
// runs that alter tags, another title's.
func tagID(t *title, s style) string {
	switch {
	case s.idsWrong && t.wrongID != "":
		return t.wrongID
	case s.idsOtherKind && t.otherKindID != "":
		return t.otherKindID
	}
	return t.id
}

// movedTo is the title whose folder a video went into, in the
// wrong-folder runs; nil for one in its own.
func movedTo(v *file, s style) *title {
	if !s.wrongFolder || v.title.moved != v {
		return nil
	}
	return v.title.host
}

// hostDirs are the folders of a video moved into h's: h's folder, and
// for a series one time in two its first season's.
func hostDirs(v *file, h *title, s style, mask bool) []string {
	hkey := strconv.Itoa(h.index)
	name := h.name
	if mask {
		name = "<Other>"
	}
	folder := name + s.year(h.year, hkey)
	if h.idKind != "" && !s.noIDs {
		folder += " [" + h.idKind + "-" + tagID(h, s) + "]"
	}
	dirs := []string{folder}
	if h.lib == "Series" && fixed(strconv.Itoa(v.index)+"inseason", 2) == 0 {
		dirs = append(dirs, seasonName(s, h.videos[0].season, "", hkey))
	}
	return dirs
}

// libOf is the library a file is in: its title's, or for a moved video
// (and its subtitles) its host's.
func libOf(f *file, s style) string {
	v := f
	if f.isSubtitle() {
		v = f.video
	}
	if h := movedTo(v, s); h != nil {
		return h.lib
	}
	return f.title.lib
}

// titleLib is the library where most of a title's videos are.
func titleLib(t *title, s style) string {
	n := map[string]int{}
	for _, v := range t.videos {
		n[libOf(v, s)]++
	}
	lib := t.lib
	for l, c := range n {
		if c > n[lib] {
			lib = l
		}
	}
	return lib
}

// inFocus says whether a run scores a file: every file, or with a focus
// only the moved videos (and their subtitles), the files of the titles
// that took one in, or the files of the titles with misleading names.
func inFocus(f *file, s style) bool {
	v := f
	if f.isSubtitle() {
		v = f.video
	}
	switch s.focus {
	case "moved":
		return f.extra == "" && movedTo(v, s) != nil
	case "hosts":
		return f.title.hosted && movedTo(v, s) == nil
	case "misleading":
		return f.title.misleading
	}
	return true
}

// titleInFocus says whether a matching run scores a title.
func titleInFocus(t *title, s style) bool {
	switch s.focus {
	case "moved":
		return t.moved != nil
	case "hosts":
		return t.hosted
	case "misleading":
		return t.misleading
	}
	return true
}
