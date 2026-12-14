package probe

import "bytes"

// SniffSize is how many of a file's first bytes Sniff needs.
const SniffSize = 8192

// Sniff is a video file's media type by its first bytes, and the demuxer
// ffprobe is made to use for it: an ISO BMFF file (MP4, QuickTime, 3GP)
// by its ftyp box, Matroska or WebM by its EBML header, an MPEG
// transport stream by its packets (188 or 192 bytes), AVI, Ogg, MPEG
// program stream (VOB), FLV, ASF (WMV) and RealMedia by their headers.
// "", "" for anything else: a disc image, a playlist, a concat list, a
// text renamed .mkv, which ffprobe is never given.
func Sniff(b []byte) (mediaType, demuxer string) {
	riff := len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "AVI "
	switch {
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		if string(b[8:12]) == "qt  " {
			return "video/quicktime", "mov"
		}
		if string(b[8:10]) == "3g" {
			return "video/3gpp", "mov"
		}
		return "video/mp4", "mov"
	case bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		if bytes.Contains(b[:min(len(b), 64)], []byte("webm")) {
			return "video/webm", "matroska"
		}
		return "video/matroska", "matroska"
	case packets(b, 0, 188), packets(b, 4, 192):
		return "video/mp2t", "mpegts"
	case riff:
		return "video/avi", "avi"
	case bytes.HasPrefix(b, []byte("OggS\x00")):
		return "video/ogg", "ogg"
	case bytes.HasPrefix(b, []byte{0, 0, 1, 0xba}):
		return "video/mpeg", "mpeg"
	case bytes.HasPrefix(b, []byte("FLV\x01")):
		return "video/x-flv", "flv"
	case bytes.HasPrefix(b, asfHeader):
		return "video/x-ms-asf", "asf"
	case bytes.HasPrefix(b, []byte(".RMF")):
		return "application/vnd.rn-realmedia", "rm"
	}
	return "", ""
}

// asfHeader is the ASF header object's GUID.
var asfHeader = []byte{0x30, 0x26, 0xb2, 0x75, 0x8e, 0x66, 0xcf, 0x11, 0xa6, 0xd9, 0x00, 0xaa, 0x00, 0x62, 0xce, 0x6c}

// packets says whether b holds transport stream packets of size n, their
// sync byte at offset from each packet's start: as many in a row as b
// holds, at least three.
func packets(b []byte, offset, n int) bool {
	count := 0
	for i := offset; i < len(b); i += n {
		if b[i] != 0x47 {
			return false
		}
		count++
	}
	return count >= 3
}
