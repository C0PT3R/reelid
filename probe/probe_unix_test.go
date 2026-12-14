//go:build unix

package probe

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// matroska is the start of a Matroska file, enough for Sniff.
var matroska = []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x88matroska")

// stub writes an executable shell script standing for ffprobe.
func stub(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// video writes a file starting as a Matroska file does.
func video(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "Lantern Bay S02E05.mkv")
	if err := os.WriteFile(p, append(matroska, make([]byte, 100)...), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProbeStub(t *testing.T) {
	// The stub checks its arguments, then answers with the path it was
	// given in the JSON, as ffprobe does in format.filename.
	args := stub(t, `
case "$*" in *"-protocol_whitelist file -f matroska -show_format -show_streams -show_chapters -i file:/dev/fd/3"*) ;; *) echo "bad args: $*" >&2; exit 1;; esac
[ -r /dev/fd/3 ] || { echo "no fd 3" >&2; exit 1; }
printf '{"streams":[{"codec_type":"video"}],"format":{"filename":"file:/dev/fd/3","duration":"1500.5","tags":{"SHOW":"Lantern Bay","SEASON":"2"}}}'
`)
	p := &Prober{FFprobe: args, Nice: 10}
	res, err := p.Probe(context.Background(), video(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.MediaType != "video/matroska" || res.File.Kind != "series" || res.File.Season != 2 || res.File.Duration != 1500.5 {
		t.Errorf("got %+v", res)
	}
	if strings.Contains(string(res.Raw), "/dev/fd/3") {
		t.Errorf("raw names the path: %s", res.Raw)
	}

	// ProbeFile: the caller's open file, read from its start.
	f, err := os.Open(video(t))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Seek(50, 0)
	if _, err := p.ProbeFile(context.Background(), f); err != nil {
		t.Errorf("ProbeFile: %v", err)
	}
}

func TestProbeFailures(t *testing.T) {
	v := video(t)
	for _, tt := range []struct {
		name, script string
		p            Prober
		want         error
	}{
		{"exit", `echo "file:/dev/fd/3: Invalid data" >&2; exit 1`, Prober{}, ErrProbe},
		{"not JSON", `echo nope`, Prober{}, ErrProbe},
		{"no streams", `echo '{"streams":[],"format":{}}'`, Prober{}, ErrNoStreams},
		{"time limit", `exec sleep 5`, Prober{Timeout: 200 * time.Millisecond}, ErrProbe},
		{"output cap", `head -c 100000 /dev/zero | tr '\0' ' '; echo '{}'`, Prober{MaxOutput: 1000}, ErrProbe},
	} {
		tt.p.FFprobe = stub(t, tt.script)
		_, err := tt.p.Probe(context.Background(), v)
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
		if err != nil && (strings.Contains(err.Error(), v) || strings.Contains(err.Error(), "/dev/fd/3")) {
			t.Errorf("%s: the error names the path: %v", tt.name, err)
		}
	}
}

func TestProbeRefuses(t *testing.T) {
	never := &Prober{FFprobe: "/nonexistent/ffprobe"} // never run
	dir := t.TempDir()
	text := filepath.Join(dir, "list.mkv")
	os.WriteFile(text, []byte("ffconcat version 1.0\nfile '/etc/passwd'\n"), 0o644)
	if _, err := never.Probe(context.Background(), text); !errors.Is(err, ErrUnknownType) {
		t.Errorf("a concat list: got %v", err)
	}
	if _, err := never.Probe(context.Background(), dir); !errors.Is(err, ErrNotRegular) {
		t.Errorf("a folder: got %v", err)
	}
	fifo := filepath.Join(dir, "pipe.mkv")
	if err := syscall.Mkfifo(fifo, 0o644); err == nil {
		if _, err := never.Probe(context.Background(), fifo); !errors.Is(err, ErrNotRegular) {
			t.Errorf("a pipe: got %v", err)
		}
	}
	_, err := never.Probe(context.Background(), filepath.Join(dir, "missing.mkv"))
	if err == nil || strings.Contains(err.Error(), "missing.mkv") {
		t.Errorf("a missing file: got %v, want an error without the path", err)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	ffmpeg, ffprobe := filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "ffprobe")
	if _, err := Find(ffmpeg); err == nil {
		t.Error("no ffprobe beside: want an error")
	}
	os.WriteFile(ffprobe, nil, 0o755)
	if got, err := Find(ffmpeg); err != nil || got != ffprobe {
		t.Errorf("beside ffmpeg: got %q, %v", got, err)
	}
	if got, err := Find(ffprobe); err != nil || got != ffprobe {
		t.Errorf("ffprobe given: got %q, %v", got, err)
	}
}

// The real ffprobe on a file ffmpeg makes, where both are installed.
func TestProbeReal(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	ffprobe, err := Find(ffmpeg)
	if err != nil {
		t.Skip("no ffprobe beside ffmpeg")
	}
	out := filepath.Join(t.TempDir(), "x.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=duration=2:size=64x48:rate=5",
		"-metadata", "title=Lantern Bay - S02E05", "-metadata", "show=Lantern Bay", "-metadata", "season=2", "-metadata", "episode=5",
		"-metadata", "TMDB=tv/79", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make the file: %v %s", err, b)
	}
	res, err := (&Prober{FFprobe: ffprobe}).Probe(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	f := res.File
	if res.MediaType != "video/matroska" || f.Kind != "series" || f.Show != "Lantern Bay" || f.Season != 2 || f.Episode != 5 ||
		f.TMDB != 79 || f.TMDBKind != "tv" || f.Duration < 1.5 {
		t.Errorf("got %s %+v", res.MediaType, f)
	}
}
