package picturetext

import (
	"math/rand"
	"testing"
)

const tw, th = 480, 80

func newFrame(bg func(x, y int) byte) Frame {
	f := Frame{W: tw, H: th, Pix: make([]byte, tw*th)}
	for y := 0; y < th; y++ {
		for x := 0; x < tw; x++ {
			f.Pix[y*tw+x] = bg(x, y)
		}
	}
	return f
}

func grey(rng *rand.Rand) func(x, y int) byte {
	return func(x, y int) byte { return byte(90 + rng.Intn(50)) }
}

// outlined draws glyph-like vertical strokes (white, 2-3 px wide, black
// outline of 2 px) over the given rows, spanning the centre fraction of the width.
func outlined(f Frame, rows []int, from, to int) {
	for _, y := range rows {
		for x := from; x < to; x += 9 {
			w := 2 + (x/9)%2
			for dx := -2; dx < w+2; dx++ {
				f.Pix[y*f.W+x+dx] = 0
			}
			for dx := 0; dx < w; dx++ {
				f.Pix[y*f.W+x+dx] = 255
			}
		}
	}
}

func textRows(a, b int) []int {
	var r []int
	for y := a; y < b; y++ {
		r = append(r, y)
	}
	return r
}

func TestHasTextOutlinedText(t *testing.T) {
	f := newFrame(grey(rand.New(rand.NewSource(1))))
	outlined(f, textRows(20, 30), 140, 340)
	outlined(f, textRows(40, 50), 160, 320)
	if !HasText(f, DefaultParams) {
		t.Fatal("outlined text not found")
	}
}

func TestHasTextInBars(t *testing.T) {
	f := newFrame(func(x, y int) byte { return 0 })
	outlined(f, textRows(30, 45), 150, 330)
	if !HasText(f, DefaultParams) {
		t.Fatal("text in black bars not found")
	}
}

func TestHasTextNegatives(t *testing.T) {
	cases := map[string]Frame{
		"black":    newFrame(func(x, y int) byte { return 0 }),
		"gradient": newFrame(func(x, y int) byte { return byte(150 + x*100/tw) }),
		"blob": func() Frame {
			f := newFrame(grey(rand.New(rand.NewSource(2))))
			for y := 20; y < 60; y++ {
				for x := 150; x < 330; x++ {
					f.Pix[y*tw+x] = 255
				}
			}
			return f
		}(),
		"corner logo": func() Frame {
			f := newFrame(grey(rand.New(rand.NewSource(3))))
			outlined(f, textRows(20, 50), 440, 470)
			return f
		}(),
	}
	for name, f := range cases {
		if HasText(f, DefaultParams) {
			t.Errorf("%s: found text", name)
		}
	}
}
