// Package probe runs ffprobe on a video file and reads what it says
// with package inside: reelid's own probing, so that a caller gives it
// an ffmpeg (or ffprobe) and a file, and keeps ffprobe's raw answer
// beside what was read from it. Analysing paths (package analyse) needs
// none of it; probing is a step before.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/C0PT3R/reelid/inside"
)

// Prober runs ffprobe on local files, safely: the file's real path
// resolved, a regular file opened read-only and checked, its media type
// sniffed from its first bytes (a type Sniff doesn't know is refused,
// unprobed), then one run of ffprobe (-show_format -show_streams
// -show_chapters) in a child process, reading the file it was handed,
// with the sniffed demuxer forced, the file protocol only, bounded probe
// size and analysis, a time limit and an output cap. The zero Prober is
// ready: ffprobe from PATH and the defaults below.
type Prober struct {
	// FFprobe is the ffprobe program (see Find); "" is "ffprobe",
	// looked up in PATH.
	FFprobe string
	// Timeout bounds a run; 0 is DefaultTimeout.
	Timeout time.Duration
	// MaxOutput bounds a run's output, in bytes; 0 is DefaultMaxOutput.
	// A run past it is stopped and fails.
	MaxOutput int
	// ProbeSize and AnalyzeDuration are ffprobe's -probesize (bytes) and
	// -analyzeduration; 0 is DefaultProbeSize, DefaultAnalyzeDuration.
	ProbeSize       int64
	AnalyzeDuration time.Duration
	// Nice, from 1 to 19, lowers each ffprobe child's priority to that
	// niceness as soon as it starts (Unix), so that reading a whole
	// library leaves the processor to everything else; 0 leaves it.
	Nice int
}

// The Prober's defaults.
const (
	DefaultTimeout         = 60 * time.Second
	DefaultMaxOutput       = 8 << 20
	DefaultProbeSize       = 32 << 20
	DefaultAnalyzeDuration = 30 * time.Second
)

// Errors of Probe. Each is wrapped with what failed; none carries the
// file's path.
var (
	// ErrNotRegular is a path that isn't a regular file once its links
	// are resolved: a directory, a pipe, a device, a socket.
	ErrNotRegular = errors.New("probe: not a regular file")
	// ErrUnknownType is a file whose first bytes say no type Sniff
	// knows: it isn't probed, and has no inside evidence.
	ErrUnknownType = errors.New("probe: unknown media type")
	// ErrProbe is a run of ffprobe that failed: its exit, its time
	// limit, its output cap, or JSON that isn't ffprobe's.
	ErrProbe = errors.New("probe: ffprobe failed")
	// ErrNoStreams is a file ffprobe found no stream in.
	ErrNoStreams = errors.New("probe: no streams")
)

// Result is one file probed: its media type (sniffed), ffprobe's answer
// as it came, for the caller to keep (it names no path), and what it
// says of the file.
type Result struct {
	MediaType string
	Raw       json.RawMessage
	File      inside.File
}

// Find gives the ffprobe to run from a path to ffmpeg: the ffprobe beside
// it, or the path itself when it names ffprobe.
func Find(ffmpeg string) (string, error) {
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	if strings.HasPrefix(strings.ToLower(filepath.Base(ffmpeg)), "ffprobe") {
		return ffmpeg, regular(ffmpeg)
	}
	p := filepath.Join(filepath.Dir(ffmpeg), "ffprobe"+exe)
	return p, regular(p)
}

// regular says whether path is a regular file (links followed).
func regular(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("probe: no ffprobe: %w", err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("probe: no ffprobe: %s is not a file", path)
	}
	return nil
}

// Probe reads the file at path: links resolved, a regular file opened
// read-only, its first bytes sniffed, then ffprobe. ctx bounds it all;
// the run has its own Timeout too.
func (p *Prober) Probe(ctx context.Context, path string) (Result, error) {
	f, real, err := openRegular(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	return p.probe(ctx, f, real)
}

// ProbeFile is Probe of a file the caller opened (and checked: nothing
// is opened again by its path, so the file read is the one checked). It
// must be a regular file (a pipe can't be read twice, and an MP4 indexed
// at its end needs its end); it stays open, read from its start whatever
// its offset.
func (p *Prober) ProbeFile(ctx context.Context, f *os.File) (Result, error) {
	st, err := f.Stat()
	if err != nil {
		return Result{}, fmt.Errorf("probe: %w", pathless(err))
	}
	if !st.Mode().IsRegular() {
		return Result{}, ErrNotRegular
	}
	return p.probe(ctx, f, f.Name())
}

func (p *Prober) probe(ctx context.Context, f *os.File, real string) (Result, error) {
	head := make([]byte, SniffSize)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return Result{}, fmt.Errorf("probe: reading the file: %w", pathless(err))
	}
	mediaType, demuxer := Sniff(head[:n])
	if demuxer == "" {
		return Result{}, ErrUnknownType
	}
	out, err := p.run(ctx, f, demuxer, childPath(real))
	if err != nil {
		return Result{}, err
	}
	var check struct {
		Streams []json.RawMessage `json:"streams"`
	}
	if err := strictJSON(out, &check); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrProbe, err)
	}
	if len(check.Streams) == 0 {
		return Result{}, ErrNoStreams
	}
	file, err := inside.Parse(out)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrProbe, err)
	}
	return Result{MediaType: mediaType, Raw: out, File: file}, nil
}

// run runs ffprobe once on the open file and returns its output, the
// path it was given replaced by "file".
func (p *Prober) run(ctx context.Context, f *os.File, demuxer, path string) ([]byte, error) {
	timeout := orDefault(p.Timeout, DefaultTimeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prog := p.FFprobe
	if prog == "" {
		prog = "ffprobe"
	}
	args := []string{"-v", "error", "-hide_banner", "-of", "json",
		"-probesize", strconv.FormatInt(orDefault(p.ProbeSize, DefaultProbeSize), 10),
		"-analyzeduration", strconv.FormatInt(orDefault(p.AnalyzeDuration, DefaultAnalyzeDuration).Microseconds(), 10),
		"-protocol_whitelist", "file", "-f", demuxer,
		"-show_format", "-show_streams", "-show_chapters",
		"-i", "file:" + path}
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = []string{}
	limit := orDefault(p.MaxOutput, DefaultMaxOutput)
	stdout := &capped{max: limit, cancel: cancel}
	stderr := &capped{max: 2048, quiet: true}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Start()
	if err == nil {
		if p.Nice > 0 {
			lower(cmd.Process.Pid, min(p.Nice, 19))
		}
		err = cmd.Wait()
	}
	switch {
	case stdout.over:
		return nil, fmt.Errorf("%w: output past %d bytes", ErrProbe, limit)
	case ctx.Err() == context.DeadlineExceeded:
		return nil, fmt.Errorf("%w: past %s", ErrProbe, timeout)
	case err != nil:
		msg := strings.ReplaceAll(strings.TrimSpace(stderr.b.String()), path, "file")
		if msg != "" {
			return nil, fmt.Errorf("%w: %v: %s", ErrProbe, pathless(err), msg)
		}
		return nil, fmt.Errorf("%w: %v", ErrProbe, pathless(err))
	}
	out := stdout.b.Bytes()
	if quoted, err := json.Marshal("file:" + path); err == nil {
		out = bytes.ReplaceAll(out, quoted[1:len(quoted)-1], []byte("file"))
	}
	return out, nil
}

// openRegular resolves path's links and opens the real file read-only:
// it must be a regular file, and the file opened the one the real path
// names. Errors never carry the path.
func openRegular(path string) (*os.File, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, "", fmt.Errorf("probe: %w", pathless(err))
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, "", fmt.Errorf("probe: resolving the path: %w", pathless(err))
	}
	st, err := os.Lstat(real)
	if err != nil {
		return nil, "", fmt.Errorf("probe: %w", pathless(err))
	}
	if !st.Mode().IsRegular() {
		return nil, "", ErrNotRegular
	}
	f, err := os.OpenFile(real, openFlags, 0)
	if err != nil {
		return nil, "", fmt.Errorf("probe: opening the file: %w", pathless(err))
	}
	fst, err := f.Stat()
	if err != nil || !fst.Mode().IsRegular() || !os.SameFile(st, fst) {
		f.Close()
		return nil, "", ErrNotRegular
	}
	return f, real, nil
}

// pathless is err without the path a *PathError or *LinkError names.
func pathless(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}

// strictJSON decodes one JSON value from b into v, nothing after it.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("data after the JSON value")
	}
	return nil
}

// orDefault is v, or def when v is 0 or less.
func orDefault[T int | int64 | time.Duration](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

// capped keeps at most max bytes: past it, it fails (and stops the
// child) or, quiet, drops the rest.
type capped struct {
	b      bytes.Buffer
	max    int
	over   bool
	quiet  bool
	cancel func()
}

func (c *capped) Write(p []byte) (int, error) {
	if c.b.Len()+len(p) > c.max {
		if c.quiet {
			c.b.Write(p[:max(0, c.max-c.b.Len())])
			return len(p), nil
		}
		c.over = true
		c.cancel()
		return 0, errors.New("output cap")
	}
	return c.b.Write(p)
}
