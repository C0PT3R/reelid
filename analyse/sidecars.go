package analyse

import (
	"path"
	"strings"

	"github.com/C0PT3R/reelid/sidecar"
)

// Sidecars: the .nfo files and artwork beside the videos, paired with
// them by where they are, as subtitles are. An .nfo named as a video
// ("<video>.nfo") is that video's; any other (movie.nfo, tvshow.nfo,
// season.nfo, a release's notes) and artwork are the title's whose
// videos the folder holds, below it too, when they are one title's only.
// What an .nfo claims weighs in a title's kind (see evidence.go); its
// IDs are matching's (see package match).

// NFO is an .nfo file and what it says.
type NFO struct {
	Path string `json:"path"`
	sidecar.NFO
}

// Artwork is an artwork file and what its name says.
type Artwork struct {
	Path string `json:"path"`
	sidecar.Art
}

// pairVideoNFOs gives each video its own .nfo ("<video>.nfo"), and the
// .nfo files left: a title's, or none's.
func pairVideoNFOs(nfos []NFO, videos []*video) []NFO {
	byBase := map[string]*video{}
	for _, x := range videos {
		byBase[strings.ToLower(path.Join(x.dir, x.fullBase))] = x
	}
	var left []NFO
	for _, n := range nfos {
		if x, ok := byBase[strings.ToLower(strings.TrimSuffix(n.Path, path.Ext(n.Path)))]; ok {
			x.v.NFO = &n
			continue
		}
		left = append(left, n)
	}
	return left
}

// attachSidecars pairs the .nfo files that aren't a video's own, and
// artwork, with the titles; the .nfo files paired with none, and the
// artwork paired with none.
func attachSidecars(nfos []NFO, art []Entry, videos []*video, titles []*Title) (unattached, ignored []string) {
	titleOf := map[*Video]*Title{}
	for _, t := range titles {
		for _, v := range t.Videos {
			titleOf[v] = t
		}
	}
	// owner is the one title whose own videos dir holds, below it too;
	// nil when it holds none, or several titles'.
	owner := func(dir string) *Title {
		var only *Title
		for _, x := range videos {
			t := titleOf[x.v]
			if t == nil || !within(x.dir, dir) {
				continue
			}
			if only != nil && only != t {
				return nil
			}
			only = t
		}
		return only
	}
	for _, n := range nfos {
		if t := owner(path.Dir(n.Path)); t != nil {
			t.NFOs = append(t.NFOs, n)
			continue
		}
		unattached = append(unattached, n.Path)
	}
	for _, e := range art {
		a, _ := sidecar.Artwork(e.Path)
		if t := owner(path.Dir(e.Path)); t != nil {
			t.Artwork = append(t.Artwork, Artwork{Path: e.Path, Art: a})
			continue
		}
		ignored = append(ignored, e.Path)
	}
	return unattached, ignored
}

// within says whether folder dir is folder top or below it.
func within(dir, top string) bool {
	return top == "." || dir == top || strings.HasPrefix(dir, top+"/")
}

// isArtwork says whether a file's name is artwork's.
func isArtwork(p string) bool {
	_, ok := sidecar.Artwork(p)
	return ok
}
