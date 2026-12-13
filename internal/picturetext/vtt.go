package picturetext

import (
	"bytes"
	"strconv"
	"strings"
)

// minOverlapMs: a cue that covers text in the picture for this long goes
// to the top, however long the cue is.
const minOverlapMs = 500

// MarkTop gives each cue of WebVTT vtt that overlaps ranges (media time)
// for at least a third of its length or minOverlapMs the cue setting
// line:0, so players draw it at the top of the picture. A cue that already
// has settings is left as it is; everything but the changed timing lines
// stays byte for byte the same.
func MarkTop(vtt []byte, ranges []Range) []byte {
	if len(ranges) == 0 {
		return vtt
	}
	var out bytes.Buffer
	changed := false
	for rest := vtt; len(rest) > 0; {
		line := rest
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line = rest[:i+1]
		}
		rest = rest[len(line):]
		body := bytes.TrimRight(line, "\r\n")
		if bytes.Contains(body, []byte("-->")) && overText(string(body), ranges) {
			out.Write(body)
			out.WriteString(" line:0")
			out.Write(line[len(body):])
			changed = true
			continue
		}
		out.Write(line)
	}
	if !changed {
		return vtt
	}
	return out.Bytes()
}

// overText reports whether timing line l ("start --> end", no settings)
// is over enough text in the picture.
func overText(l string, ranges []Range) bool {
	f := strings.Fields(l)
	if len(f) != 3 || f[1] != "-->" {
		return false
	}
	from, ok1 := vttMs(f[0])
	to, ok2 := vttMs(f[2])
	if !ok1 || !ok2 || to <= from {
		return false
	}
	var overlap int64
	for _, r := range ranges {
		if a, b := max(from, r.FromMs), min(to, r.ToMs); b > a {
			overlap += b - a
		}
	}
	return overlap > 0 && (overlap*3 >= to-from || overlap >= minOverlapMs)
}

// vttMs parses a WebVTT timestamp, [hh:]mm:ss.ttt, in milliseconds.
func vttMs(s string) (int64, bool) {
	hms, frac, ok := strings.Cut(s, ".")
	if !ok || len(frac) != 3 {
		return 0, false
	}
	parts := strings.Split(hms, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var ms int64
	for _, p := range append(parts, frac) {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return 0, false
		}
	}
	for _, p := range parts {
		n, _ := strconv.ParseInt(p, 10, 64)
		ms = ms*60 + n
	}
	n, _ := strconv.ParseInt(frac, 10, 64)
	return ms*1000 + n, true
}
