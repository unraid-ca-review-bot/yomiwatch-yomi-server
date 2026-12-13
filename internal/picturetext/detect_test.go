package picturetext

import (
	"image"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tw, th = FrameW, FrameH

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
// outline of 2 px) over the given rows, from x = from to x = to.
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
	outlined(f, textRows(40, 56), 280, 680)
	outlined(f, textRows(76, 92), 320, 640)
	if !HasText(f, DefaultParams) {
		t.Fatal("outlined text not found")
	}
}

func TestHasTextInBars(t *testing.T) {
	f := newFrame(func(x, y int) byte { return 0 })
	outlined(f, textRows(60, 76), 300, 660)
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
			for y := 40; y < 120; y++ {
				for x := 300; x < 660; x++ {
					f.Pix[y*tw+x] = 255
				}
			}
			return f
		}(),
		"corner logo": func() Frame {
			f := newFrame(grey(rand.New(rand.NewSource(3))))
			outlined(f, textRows(40, 56), 880, 940)
			return f
		}(),
		// Hatching over the whole height, as in a drawn picture: no line of text.
		"texture": func() Frame {
			f := newFrame(grey(rand.New(rand.NewSource(4))))
			outlined(f, textRows(0, th), 200, 760)
			return f
		}(),
		"off centre": func() Frame {
			f := newFrame(grey(rand.New(rand.NewSource(5))))
			outlined(f, textRows(60, 76), 100, 400)
			return f
		}(),
	}
	for name, f := range cases {
		if HasText(f, DefaultParams) {
			t.Errorf("%s: found text", name)
		}
	}
}

// TestHasTextRealFrames runs the detector on frames of real videos (the
// bottom 30% at FrameW × FrameH): text_* show burned-in subtitles, none_*
// show no subtitle: cartoons (where the first detector found text), a light
// table and a dark scene with fire.
func TestHasTextRealFrames(t *testing.T) {
	paths, _ := filepath.Glob(filepath.Join("testdata", "*.png"))
	if len(paths) == 0 {
		t.Fatal("no frames in testdata")
	}
	for _, path := range paths {
		f := loadFrame(t, path)
		want := strings.HasPrefix(filepath.Base(path), "text_")
		if got := HasText(f, DefaultParams); got != want {
			t.Errorf("%s: HasText = %v, want %v", filepath.Base(path), got, want)
		}
	}
}

func loadFrame(t *testing.T, path string) Frame {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := img.(*image.Gray)
	if !ok || g.Bounds().Dx() != FrameW || g.Bounds().Dy() != FrameH {
		t.Fatalf("%s: want a %d×%d gray PNG", path, FrameW, FrameH)
	}
	f := Frame{W: FrameW, H: FrameH, Pix: make([]byte, FrameW*FrameH)}
	for y := 0; y < FrameH; y++ {
		copy(f.Pix[y*FrameW:(y+1)*FrameW], g.Pix[y*g.Stride:y*g.Stride+FrameW])
	}
	return f
}
