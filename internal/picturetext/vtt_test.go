package picturetext

import (
	"bytes"
	"testing"
)

func TestMarkTopOverlap(t *testing.T) {
	for _, c := range []struct {
		name   string
		timing string
		ranges []Range
		want   string
	}{
		{"half a second of a two second cue", "00:23:38.000 --> 00:23:40.000",
			[]Range{{1418500, 1419000}}, "00:23:38.000 --> 00:23:40.000 line:0"},
		{"one second of a ten second cue", "00:23:30.000 --> 00:23:40.000",
			[]Range{{1418000, 1419000}}, "00:23:30.000 --> 00:23:40.000 line:0"},
		{"0.4 s of a three second cue", "00:23:37.000 --> 00:23:40.000",
			[]Range{{1419600, 1420500}}, "00:23:37.000 --> 00:23:40.000"},
		{"a third of a cue, under 0.5 s", "00:00:01.000 --> 00:00:01.900",
			[]Range{{1000, 1300}}, "00:00:01.000 --> 00:00:01.900 line:0"},
		{"two ranges add up", "00:00:10.000 --> 00:00:13.000",
			[]Range{{9000, 10300}, {12700, 20000}}, "00:00:10.000 --> 00:00:13.000 line:0"},
		{"no overlap", "00:00:10.000 --> 00:00:12.000",
			[]Range{{12000, 20000}}, "00:00:10.000 --> 00:00:12.000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := "WEBVTT\n\n" + c.timing + "\nText\n"
			got := string(MarkTop([]byte(in), c.ranges))
			if want := "WEBVTT\n\n" + c.want + "\nText\n"; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestMarkTopKeepsSettings(t *testing.T) {
	in := []byte("WEBVTT\n\n00:23:38.000 --> 00:23:40.000 align:start\nText\n")
	if got := MarkTop(in, []Range{{1418000, 1420000}}); !bytes.Equal(got, in) {
		t.Fatalf("got %q", got)
	}
}

func TestMarkTopFormats(t *testing.T) {
	r := []Range{{1418000, 1420000}}
	in := "WEBVTT\r\n\r\nNOTE made by Yomi\r\nmore note\r\n\r\ncue-1\r\n23:38.000 --> 23:40.000\r\nLine one\r\nLine two\r\n\r\n" +
		"2\r\n00:00:01.000 --> 00:00:02.000\r\nEarly\r\n"
	want := "WEBVTT\r\n\r\nNOTE made by Yomi\r\nmore note\r\n\r\ncue-1\r\n23:38.000 --> 23:40.000 line:0\r\nLine one\r\nLine two\r\n\r\n" +
		"2\r\n00:00:01.000 --> 00:00:02.000\r\nEarly\r\n"
	if got := string(MarkTop([]byte(in), r)); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// LF, and a last line without a newline.
	in = "WEBVTT\n\n1\n23:38.000 --> 23:40.000"
	if got := string(MarkTop([]byte(in), r)); got != in+" line:0" {
		t.Fatalf("got %q", got)
	}
}

func TestMarkTopNoRanges(t *testing.T) {
	in := []byte("WEBVTT\n\n00:23:38.000 --> 00:23:40.000\nText\n")
	if got := MarkTop(in, nil); !bytes.Equal(got, in) {
		t.Fatalf("got %q", got)
	}
	bad := []byte("WEBVTT\n\nxx:38.000 --> 00:23:40.000\nText\n")
	if got := MarkTop(bad, []Range{{0, 1 << 40}}); !bytes.Equal(got, bad) {
		t.Fatalf("bad timing changed: %q", got)
	}
}
