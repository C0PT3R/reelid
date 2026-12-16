package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/C0PT3R/reelid/analyse"
)

func TestReadNFOs(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Quiet Harbor (1998)/movie.nfo", "<movie><title>Quiet Harbor</title></movie>")
	write("Big (2001)/movie.nfo", strings.Repeat("x", maxNFO+1))
	listing := strings.Join([]string{
		"f\t42\t" + dir + "/Quiet Harbor (1998)/movie.nfo",
		"f\t1\t" + dir + "/Big (2001)/movie.nfo",
		"f\t1\t" + dir + "/Gone (2005)/movie.nfo",
		"f\t9\t" + dir + "/Quiet Harbor (1998)/Quiet Harbor (1998).mkv",
	}, "\n")
	entries, err := ReadListing(strings.NewReader(listing))
	if err != nil {
		t.Fatal(err)
	}
	entries, root := relative(entries, dir)
	if root != dir+"/" || entries[0].Path != "Quiet Harbor (1998)/movie.nfo" {
		t.Fatalf("root %q, path %q", root, entries[0].Path)
	}
	readNFOs(entries, root)
	want := []bool{true, false, false, false} // read; too large; missing; not an .nfo
	for i, e := range entries {
		if (e.Data != nil) != want[i] {
			t.Errorf("%s: read %v, want %v", e.Path, e.Data != nil, want[i])
		}
	}
	found := false
	for _, title := range analyse.Analyse(entries).Titles {
		for _, n := range title.NFOs {
			found = found || title.Name == "Quiet Harbor" && n.Title == "Quiet Harbor"
		}
	}
	if !found {
		t.Error("the .nfo read is not its title's")
	}
}
