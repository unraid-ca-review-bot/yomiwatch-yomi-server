package picturetext

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/yomiwatch/yomi-server/internal/lowprio"
	"github.com/yomiwatch/yomi-server/internal/speech"
)

// StepMs is the time between two analysed frames.
const StepMs = 500

const (
	frameW = 480
	frameH = 80
)

func ffmpegArgs(path string) []string {
	return []string{"-v", "error", "-nostdin", "-i", path, "-map", "0:v:0", "-an", "-sn",
		"-vf", "fps=2,crop=iw:ih*0.3:0:ih*0.7,scale=480:80,format=gray", "-f", "rawvideo", "-"}
}

// Analyse decodes the bottom 30% of the video at two frames a second, at the
// lowest priority, and returns the ranges where text is burned into it.
func Analyse(ctx context.Context, ffmpeg, path string, durationS float64, p Params) ([]Range, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, ffmpegArgs(path)...)
	cmd.WaitDelay = 2 * time.Second
	var stderr speech.Tail
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	lowprio.Process(cmd.Process.Pid)
	var text []bool
	if durationS > 0 {
		text = make([]bool, 0, int(durationS*1000/StepMs)+1)
	}
	buf := make([]byte, frameW*frameH)
	var rerr error
	for {
		if _, rerr = io.ReadFull(out, buf); rerr != nil {
			break
		}
		text = append(text, HasText(Frame{W: frameW, H: frameH, Pix: buf}, p))
	}
	if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
		rerr = nil // a cut-off last frame is dropped
	} else {
		_ = out.Close()
	}
	werr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rerr != nil {
		return nil, rerr
	}
	if werr != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", werr, strings.TrimSpace(stderr.String()))
	}
	return Ranges(text, StepMs), nil
}
