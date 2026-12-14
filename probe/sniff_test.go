package probe

import (
	"bytes"
	"testing"
)

func TestSniff(t *testing.T) {
	ts := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 4)
	m2ts := bytes.Repeat(append([]byte{0, 0, 0, 0, 0x47}, make([]byte, 187)...), 4)
	for _, tt := range []struct {
		name     string
		head     []byte
		typ, dmx string
	}{
		{"mp4", []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00"), "video/mp4", "mov"},
		{"quicktime", []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x02\x00"), "video/quicktime", "mov"},
		{"matroska", []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x88matroska"), "video/matroska", "matroska"},
		{"webm", []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm"), "video/webm", "matroska"},
		{"ts", ts, "video/mp2t", "mpegts"},
		{"m2ts", m2ts, "video/mp2t", "mpegts"},
		{"avi", []byte("RIFF\x00\x00\x00\x00AVI LIST"), "video/avi", "avi"},
		{"vob", []byte{0, 0, 1, 0xba, 0x44}, "video/mpeg", "mpeg"},
		{"wmv", append(asfHeader, 0, 0), "video/x-ms-asf", "asf"},
		{"rmvb", []byte(".RMF\x00\x00\x00\x12"), "application/vnd.rn-realmedia", "rm"},
		{"concat list", []byte("ffconcat version 1.0\nfile '/etc/passwd'\n"), "", ""},
		{"playlist", []byte("#EXTM3U\n"), "", ""},
		{"empty", nil, "", ""},
	} {
		typ, dmx := Sniff(tt.head)
		if typ != tt.typ || dmx != tt.dmx {
			t.Errorf("%s: got %q %q, want %q %q", tt.name, typ, dmx, tt.typ, tt.dmx)
		}
	}
}
