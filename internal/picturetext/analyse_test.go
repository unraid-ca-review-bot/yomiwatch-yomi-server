package picturetext

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAnalyseReadsFrames(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "t.mp4")
	// Mid-grey picture; from 1 to 3 s a line of thin white strokes on black in
	// the bottom band.
	en := ":enable='between(t,1,3)'"
	vf := "drawbox=x=iw*0.3:y=ih*0.82:w=iw*0.4:h=ih*0.14:color=black:t=fill" + en
	for i := 0; i < 16; i++ {
		vf += fmt.Sprintf(",drawbox=x=iw*0.3+%d:y=ih*0.86:w=6:h=ih*0.03:color=white:t=fill%s", 30*i+10, en)
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=gray:s=1280x720:r=10:d=4",
		"-vf", vf, "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make video: %v: %s", err, out)
	}
	got, err := Analyse(context.Background(), ffmpeg, path, 4, DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("ranges = %v", got)
	}
	if d := got[0].FromMs - 1000; d < -500 || d > 500 {
		t.Errorf("from = %d", got[0].FromMs)
	}
	if d := got[0].ToMs - 3000; d < -500 || d > 500 {
		t.Errorf("to = %d", got[0].ToMs)
	}
}
