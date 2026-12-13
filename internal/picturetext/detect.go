// Package picturetext finds the stretches of a video where text is burned
// into the bottom of the picture, so a subtitle can be shown elsewhere.
package picturetext

// Frame is a gray picture, row-major, one byte per pixel.
type Frame struct {
	W, H int
	Pix  []byte
}

// Params are the thresholds of the detector, in pixels of the frame that
// Analyse reads (FrameW × FrameH).
type Params struct {
	Bright    byte // a pixel at least this bright can be part of a glyph stroke
	Contrast  byte // a stroke is at least this much brighter than a pixel on each side
	Reach     int  // how far (px) that darker pixel may be from the stroke
	MaxStroke int  // the widest bright run (px) that still counts as a stroke
	MaxGap    int  // the widest gap (px) between two strokes of one line of text
	MinRowHit int  // strokes a row needs in one line of text
	MinBand   int  // rows of text a line needs at least …
	MaxBand   int  // … and at most
	MinWidth  int  // the narrowest line of text (px)
	Centre    int  // how far (px) the middle of a line may be from the middle of the picture
	Margin    int  // rows above and below a line that must not look like text …
	Beside    int  // … that is: have fewer strokes than this % of the line's rows
}

// DefaultParams are the values the detector uses.
var DefaultParams = Params{
	Bright: 190, Contrast: 80, Reach: 3, MaxStroke: 6, MaxGap: 40, MinRowHit: 8,
	MinBand: 5, MaxBand: 26, MinWidth: 40, Centre: 60, Margin: 5, Beside: 50,
}

// span is the line of text one row crosses: the strokes from left to right.
type span struct {
	left, right, strokes int
}

// HasText reports whether the frame shows a line of subtitle text: a band
// of rows, as high as a line of text, full of thin bright strokes with
// darker pixels on both sides, close together, centred in the picture, with
// no such strokes right above and below it.
func HasText(f Frame, p Params) bool {
	if f.W == 0 || f.H == 0 || len(f.Pix) < f.W*f.H {
		return false
	}
	rows := make([]span, f.H)
	for y := range rows {
		rows[y] = rowSpan(f, y, p)
	}
	isText := func(y int) bool { return y >= 0 && y < f.H && rows[y].strokes >= p.MinRowHit }
	for y := 0; y < f.H; y++ {
		if !isText(y) {
			continue
		}
		// A band: text rows, with gaps of a single row.
		top, bottom := y, y
		for isText(bottom+1) || isText(bottom+2) {
			if isText(bottom + 1) {
				bottom++
			} else {
				bottom += 2
			}
		}
		y = bottom
		if lineAt(f, rows, top, bottom, p) {
			return true
		}
	}
	return false
}

// lineAt reports whether the band of text rows top…bottom is a line of
// subtitle text.
func lineAt(f Frame, rows []span, top, bottom int, p Params) bool {
	h := bottom - top + 1
	if h < p.MinBand || h > p.MaxBand {
		return false
	}
	// The extent of the line: the median left and right of its rows.
	var ls, rs, ns []int
	for y := top; y <= bottom; y++ {
		if rows[y].strokes >= p.MinRowHit {
			ls = append(ls, rows[y].left)
			rs = append(rs, rows[y].right)
			ns = append(ns, rows[y].strokes)
		}
	}
	left, right, strokes := median(ls), median(rs), median(ns)
	if right-left < p.MinWidth {
		return false
	}
	if mid := (left + right) / 2; mid-f.W/2 > p.Centre || f.W/2-mid > p.Centre {
		return false
	}
	// Nothing like text right above and below the line.
	for _, y := range []int{top - p.Margin, bottom + p.Margin} {
		if y < 0 || y >= f.H {
			continue
		}
		if n := strokesIn(f, y, left, right, p); n*100 >= strokes*p.Beside {
			return false
		}
	}
	return true
}

// rowSpan finds in row y the longest run of strokes, each at most MaxGap
// from the next, in the middle 80% of the row.
func rowSpan(f Frame, y int, p Params) span {
	from, to := f.W/10, f.W-f.W/10
	var best, cur span
	last := -1 << 30
	forStrokes(f, y, from, to, p, func(a, b int) {
		if a-last > p.MaxGap {
			cur = span{left: a}
		}
		cur.strokes++
		cur.right = b
		last = b
		if cur.strokes > best.strokes {
			best = cur
		}
	})
	return best
}

func strokesIn(f Frame, y, from, to int, p Params) int {
	n := 0
	forStrokes(f, y, from, to, p, func(a, b int) { n++ })
	return n
}

// forStrokes calls fn with every stroke [a, b) in row y between from and to:
// a run of bright pixels at most MaxStroke wide with, on both sides within
// Reach, a pixel at least Contrast darker than the brightest of the run.
func forStrokes(f Frame, y, from, to int, p Params, fn func(a, b int)) {
	row := f.Pix[y*f.W : (y+1)*f.W]
	for x := from; x < to; x++ {
		if row[x] < p.Bright {
			continue
		}
		a := x
		peak := row[x]
		for x < f.W && row[x] >= p.Bright {
			if row[x] > peak {
				peak = row[x]
			}
			x++
		}
		b := x
		if b-a > p.MaxStroke {
			continue
		}
		if darker(row, a-1, -1, peak, p) && darker(row, b, 1, peak, p) {
			fn(a, b)
		}
	}
}

// darker reports whether, from x on in direction dir, within Reach pixels,
// one is at least Contrast darker than peak.
func darker(row []byte, x, dir int, peak byte, p Params) bool {
	for i := 0; i < p.Reach; i++ {
		if x < 0 || x >= len(row) {
			return false
		}
		if int(row[x])+int(p.Contrast) <= int(peak) {
			return true
		}
		x += dir
	}
	return false
}

func median(v []int) int {
	if len(v) == 0 {
		return 0
	}
	s := append([]int(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}
