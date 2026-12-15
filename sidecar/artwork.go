package sidecar

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Art is what an artwork's name says.
type Art struct {
	// SeasonArt is a season's artwork ("season02-poster.jpg",
	// "season-specials-banner.jpg", "season-all-poster.jpg"): it is
	// found in a series' folder only.
	SeasonArt bool `json:"seasonArt,omitempty"`
	// Season is a season artwork's season (0 for the specials); -1 for
	// all of them, or for artwork that isn't a season's.
	Season int `json:"season"`
}

// Artwork says whether a file's name is artwork's, as media centres name
// it (poster.jpg, fanart.jpg, folder.jpg, <video>-poster.jpg,
// season02-poster.jpg…), and what it says.
func Artwork(name string) (Art, bool) {
	ext := strings.ToLower(path.Ext(name))
	if !imageExtensions[ext] {
		return Art{}, false
	}
	base := strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	if m := seasonArt.FindStringSubmatch(base); m != nil {
		switch m[1] {
		case "all":
			return Art{SeasonArt: true, Season: -1}, true
		case "specials":
			return Art{SeasonArt: true, Season: 0}, true
		}
		n, _ := strconv.Atoi(m[1])
		return Art{SeasonArt: true, Season: n}, true
	}
	kind := base
	if i := strings.LastIndexAny(base, "-."); i >= 0 {
		kind = base[i+1:]
	}
	if artKinds[kind] {
		return Art{Season: -1}, true
	}
	return Art{}, false
}

var (
	imageExtensions = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".tbn": true}
	seasonArt       = regexp.MustCompile(`^season[ ._-]?(\d{1,3}|all|specials)[-.](?:poster|banner|fanart|landscape|thumb)$`)
	artKinds        = map[string]bool{"poster": true, "fanart": true, "banner": true, "clearlogo": true, "clearart": true,
		"landscape": true, "logo": true, "thumb": true, "folder": true, "backdrop": true, "background": true, "cover": true,
		"disc": true, "discart": true, "keyart": true, "characterart": true}
)
