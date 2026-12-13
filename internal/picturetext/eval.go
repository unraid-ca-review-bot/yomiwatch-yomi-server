//go:build ignore

// Dev tool to tune the detector on real files:
//
//	go run internal/picturetext/eval.go [-ffmpeg ffmpeg] FILE[=TRUTH.srt]…
//
// It prints per file the ranges with text, the seconds with text and the time
// taken. With a truth SRT it also prints the recall: the share of truth cues
// that overlap any range.
//
// Or on folders of frames (gray PNGs of the bottom 30% of the picture, two a
// second, named after media time × 2, e.g. 002836.png = 1418 s):
//
//	go run internal/picturetext/eval.go -dir [-v] DIR[=LABELS]…
//
// LABELS has one line per stretch, "FROM TO KIND" in seconds: KIND "sub" is
// a burned-in subtitle line that should be found, "text" is other real text
// (credits, signs) that may be found. It prints per folder the ranges, the
// seconds, the false ranges and seconds (outside any label) and the recall of
// the "sub" lines.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	dir := flag.Bool("dir", false, "arguments are folders of PNG frames")
	verbose := flag.Bool("v", false, "print every range")
	w := flag.Int("w", picturetext.FrameW, "width the frames are scaled to")
	h := flag.Int("h", picturetext.FrameH, "height the frames are scaled to")
	flag.Parse()
	if *dir {
		evalDirs(flag.Args(), *w, *h, *verbose)
		return
	}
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

type label struct {
	from, to int64 // ms
	sub      bool
}

func labels(path string) ([]label, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []label
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var a, b float64
		var kind string
		if _, err := fmt.Sscan(line, &a, &b, &kind); err != nil {
			return nil, fmt.Errorf("%q: %v", line, err)
		}
		out = append(out, label{int64(a * 1000), int64(b * 1000), kind == "sub"})
	}
	return out, sc.Err()
}

// loadFrame reads a gray PNG and scales it down to w×h by averaging blocks.
func loadFrame(path string, w, h int) (picturetext.Frame, error) {
	file, err := os.Open(path)
	if err != nil {
		return picturetext.Frame{}, err
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		return picturetext.Frame{}, err
	}
	g, ok := img.(*image.Gray)
	if !ok {
		g = image.NewGray(img.Bounds())
		draw.Draw(g, g.Bounds(), img, img.Bounds().Min, draw.Src)
	}
	sw, sh := g.Bounds().Dx(), g.Bounds().Dy()
	f := picturetext.Frame{W: w, H: h, Pix: make([]byte, w*h)}
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			sum, n := 0, 0
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += int(g.Pix[yy*g.Stride+xx])
					n++
				}
			}
			f.Pix[y*w+x] = byte((sum + n/2) / n)
		}
	}
	return f, nil
}

func evalDirs(args []string, w, h int, verbose bool) {
	var negS, negFalseS float64
	var negRanges, negFalse int
	var negDur float64
	for _, arg := range args {
		dir, truth, _ := strings.Cut(arg, "=")
		names, _ := filepath.Glob(filepath.Join(dir, "*.png"))
		sort.Strings(names)
		if len(names) == 0 {
			fmt.Printf("%s: no frames\n", dir)
			continue
		}
		first, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(names[0]), ".png"))
		var text []bool
		for _, n := range names {
			f, err := loadFrame(n, w, h)
			if err != nil {
				fmt.Printf("%s: %v\n", n, err)
				return
			}
			text = append(text, picturetext.HasText(f, picturetext.DefaultParams))
		}
		var ls []label
		if truth != "" {
			var err error
			if ls, err = labels(truth); err != nil {
				fmt.Printf("%s: %v\n", truth, err)
				return
			}
		}
		offset := int64(first) * picturetext.StepMs
		ranges := picturetext.Ranges(text, picturetext.StepMs)
		var total, falseMs int64
		nFalse := 0
		for i := range ranges {
			ranges[i].FromMs += offset
			ranges[i].ToMs += offset
			r := ranges[i]
			total += r.ToMs - r.FromMs
			in := int64(0) // ms of the range inside a label
			for ms := r.FromMs; ms < r.ToMs; ms += 100 {
				for _, l := range ls {
					if ms >= l.from-500 && ms < l.to+500 {
						in += 100
						break
					}
				}
			}
			mark := ""
			if in == 0 {
				nFalse++
				mark = " FALSE"
			}
			falseMs += r.ToMs - r.FromMs - in
			if verbose {
				fmt.Printf("  %.1f-%.1f s%s\n", float64(r.FromMs)/1000, float64(r.ToMs)/1000, mark)
			}
		}
		dur := float64(len(names)) / 2
		fmt.Printf("%-14s %3d ranges %6.1f s  false %3d ranges %6.1f s", filepath.Base(dir), len(ranges), float64(total)/1000, nFalse, float64(falseMs)/1000)
		subs, hit := 0, 0
		var missed []string
		for _, l := range ls {
			if !l.sub {
				continue
			}
			subs++
			found := false
			for _, r := range ranges {
				if l.from < r.ToMs && r.FromMs < l.to {
					found = true
					break
				}
			}
			if found {
				hit++
			} else {
				missed = append(missed, fmt.Sprintf("%.1f", float64(l.from)/1000))
			}
		}
		if subs > 0 {
			fmt.Printf("  recall %d/%d (%.0f%%)", hit, subs, 100*float64(hit)/float64(subs))
			if verbose && len(missed) > 0 {
				fmt.Printf(" missed %s", strings.Join(missed, " "))
			}
		} else {
			negS += float64(total) / 1000
			negFalseS += float64(falseMs) / 1000
			negRanges += len(ranges)
			negFalse += nFalse
			negDur += dur
		}
		fmt.Println()
	}
	if negDur > 0 {
		hours := negDur / 3600
		fmt.Printf("negatives %.0f min: %d ranges %.1f s; false %d ranges %.1f s = %.1f ranges/h %.1f s/h\n",
			negDur/60, negRanges, negS, negFalse, negFalseS, float64(negFalse)/hours, negFalseS/hours)
	}
}
