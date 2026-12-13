//go:build ignore

// Dev tool to tune the detector on real files:
//
//	go run internal/picturetext/eval.go [-ffmpeg ffmpeg] FILE[=TRUTH.srt]…
//
// It prints per file the ranges with text, the seconds with text and the time
// taken. With a truth SRT it also prints the recall: the share of truth cues
// that overlap any range.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yomiwatch/yomi-server/internal/picturetext"
)

var ts = regexp.MustCompile(`(\d+):(\d+):(\d+)[,.](\d+) --> (\d+):(\d+):(\d+)[,.](\d+)`)

func ms(h, m, s, f string) int64 {
	a, _ := strconv.Atoi(h)
	b, _ := strconv.Atoi(m)
	c, _ := strconv.Atoi(s)
	d, _ := strconv.Atoi(f)
	return int64(((a*60+b)*60+c)*1000 + d)
}

func cues(path string) ([]picturetext.Range, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []picturetext.Range
	for _, m := range ts.FindAllStringSubmatch(string(b), -1) {
		out = append(out, picturetext.Range{FromMs: ms(m[1], m[2], m[3], m[4]), ToMs: ms(m[5], m[6], m[7], m[8])})
	}
	return out, nil
}

func main() {
	ffmpeg := flag.String("ffmpeg", "ffmpeg", "ffmpeg binary")
	flag.Parse()
	for _, arg := range flag.Args() {
		file, truth, _ := strings.Cut(arg, "=")
		start := time.Now()
		ranges, err := picturetext.Analyse(context.Background(), *ffmpeg, file, 0, picturetext.DefaultParams)
		took := time.Since(start)
		if err != nil {
			fmt.Printf("%s: %v\n", file, err)
			continue
		}
		var total int64
		for _, r := range ranges {
			total += r.ToMs - r.FromMs
			fmt.Printf("  %d-%d ms\n", r.FromMs, r.ToMs)
		}
		fmt.Printf("%s: %d ranges, %.1f s with text, took %s\n", file, len(ranges), float64(total)/1000, took.Round(time.Millisecond))
		if truth == "" {
			continue
		}
		cs, err := cues(truth)
		if err != nil {
			fmt.Printf("  truth: %v\n", err)
			continue
		}
		hit := 0
		for _, c := range cs {
			for _, r := range ranges {
				if c.FromMs < r.ToMs && r.FromMs < c.ToMs {
					hit++
					break
				}
			}
		}
		if len(cs) > 0 {
			fmt.Printf("  recall: %d/%d cues (%.0f%%)\n", hit, len(cs), 100*float64(hit)/float64(len(cs)))
		}
	}
}
