package picturetext

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestFFmpegArgs(t *testing.T) {
	s := strings.Join(ffmpegArgs("/v.mkv"), " ")
	for _, want := range []string{"-map 0:V:0", "-fps_mode passthrough", "-f rawvideo"} {
		if !strings.Contains(s, want) {
			t.Errorf("args %q lack %q", s, want)
		}
	}
	if strings.Index(s, "-fps_mode") < strings.Index(s, "-i /v.mkv") {
		t.Errorf("-fps_mode must be an output option: %q", s)
	}
}

// A video that starts 2 s after the audio: frame 0 is the video's own first
// frame, not a copy padded in front of it, so the ranges are relative to the
// video's start (the worker adds that start).
func TestAnalyseVideoStartsLate(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "late.mkv")
	// Text from 1 s of the video's own time to its end (10 s).
	en := ":enable='gte(t,3)'" // t counts from the file's start
	vf := "drawbox=x=iw*0.3:y=ih*0.82:w=iw*0.4:h=ih*0.14:color=black:t=fill" + en
	for i := 0; i < 16; i++ {
		vf += fmt.Sprintf(",drawbox=x=iw*0.3+%d:y=ih*0.86:w=6:h=ih*0.03:color=white:t=fill%s", 30*i+10, en)
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-itsoffset", "2", "-f", "lavfi", "-i", "color=c=gray:s=1280x720:r=10:d=10",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "12",
		"-map", "0:v", "-map", "1:a", "-vf", vf, "-pix_fmt", "yuv420p", "-c:v", "libx264", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make video: %v: %s", err, out)
	}
	got, err := Analyse(context.Background(), ffmpeg, path, 12, DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	// 20 frames for the 10 s of video: text from frame 2 to frame 19.
	if want := []Range{{750, 9750}}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("ranges = %v, want %v", got, want)
	}
}
