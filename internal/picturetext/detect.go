// Package picturetext finds the stretches of a video where text is burned
// into the bottom of the picture, so a subtitle can be shown elsewhere.
package picturetext

// Frame is a gray picture, row-major, one byte per pixel.
type Frame struct {
	W, H int
	Pix  []byte
}

// Params are the thresholds of the detector.
type Params struct {
	Bright         byte // a pixel at least this bright can be part of a glyph
	Dark           byte // a pixel at most this dark can be part of an outline
	Reach          int  // how far (px) an outline pixel may be from a glyph pixel
	MinRowHits     int  // edge-bright pixels a row needs in the centre
	MinTransitions int  // bright/dark changes a row needs in the centre
	MinRows        int  // text rows needed within one window
	Window         int  // window height in rows
}

// DefaultParams are the starting values for the detector.
var DefaultParams = Params{Bright: 200, Dark: 60, Reach: 2, MinRowHits: 6, MinTransitions: 8, MinRows: 4, Window: 20}

// HasText reports whether the frame shows text: outlined glyphs, bright
// pixels right next to dark ones, in several rows close together, in the
// centre of the picture.
func HasText(f Frame, p Params) bool {
	if f.W == 0 || f.H == 0 || len(f.Pix) < f.W*f.H {
		return false
	}
	from, to := f.W/10, f.W-f.W/10
	rows := make([]bool, f.H)
	for y := 0; y < f.H; y++ {
		rows[y] = isTextRow(f, y, from, to, p)
	}
	n := 0
	for y := 0; y < f.H; y++ {
		if rows[y] {
			n++
		}
		if y >= p.Window && rows[y-p.Window] {
			n--
		}
		if n >= p.MinRows {
			return true
		}
	}
	return false
}

func isTextRow(f Frame, y, from, to int, p Params) bool {
	hits, transitions := 0, 0
	last := 0 // 1 bright, -1 dark
	for x := from; x < to; x++ {
		v := f.Pix[y*f.W+x]
		switch {
		case v >= p.Bright:
			if last == -1 {
				transitions++
			}
			last = 1
			if darkNear(f, x, y, p) {
				hits++
			}
		case v <= p.Dark:
			if last == 1 {
				transitions++
			}
			last = -1
		}
	}
	return hits >= p.MinRowHits && transitions >= p.MinTransitions
}

func darkNear(f Frame, x, y int, p Params) bool {
	for d := 1; d <= p.Reach; d++ {
		if x-d >= 0 && f.Pix[y*f.W+x-d] <= p.Dark || x+d < f.W && f.Pix[y*f.W+x+d] <= p.Dark ||
			y-d >= 0 && f.Pix[(y-d)*f.W+x] <= p.Dark || y+d < f.H && f.Pix[(y+d)*f.W+x] <= p.Dark {
			return true
		}
	}
	return false
}
