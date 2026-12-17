package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yomiwatch/yomi-server/internal/lowprio"
	"github.com/yomiwatch/yomi-server/internal/probe"
	"github.com/yomiwatch/yomi-server/internal/proccost"
	"github.com/yomiwatch/yomi-server/internal/subsync"
)

const cacheFile = "speech.json"

// Source finds the speech of a video by decoding its audio with ffmpeg and
// caches the result per file version.
type Source struct {
	FFmpeg   string
	CacheDir func(fileID int64) string
}

type speechCache struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"`
	// Track is the index of the audio stream the speech comes from; nil
	// in a cache written before it was kept (the track choice was the
	// same then, so it still counts).
	Track     *int       `json:"track,omitempty"`
	Intervals [][2]int64 `json:"intervals"`
}

// AudioTrack picks the default audio track, else the first, skipping tracks
// whose title contains "commentary".
func AudioTrack(info probe.Info) (index, channels int, ok bool) {
	var first *probe.Audio
	for i := range info.Audio {
		a := &info.Audio[i]
		if strings.Contains(strings.ToLower(a.Title), "commentary") {
			continue
		}
		if a.Default {
			return a.Index, a.Channels, true
		}
		if first == nil {
			first = a
		}
	}
	if first == nil {
		return 0, 0, false
	}
	return first.Index, first.Channels, true
}

func ffmpegArgs(path string, index, channels int) []string {
	// -threads before -i applies to the decoder as well.
	args := []string{"-nostdin", "-v", "error", "-threads", "1", "-i", path, "-map", fmt.Sprintf("0:%d", index), "-vn", "-sn", "-dn"}
	if channels >= 6 {
		// Dialogue lives in the centre channel of 5.1 and 7.1 mixes.
		// Smaller layouts (2.1, quad) may have none: downmixed instead.
		args = append(args, "-af", "pan=mono|c0=FC")
	} else {
		args = append(args, "-ac", "1")
	}
	return append(args, "-ar", "16000", "-f", "s16le", "pipe:1")
}

// Speech returns the speech intervals of the video's audio, or nil, nil when
// it has no audio.
func (s Source) Speech(ctx context.Context, fileID int64, path string, info probe.Info) ([]subsync.Interval, error) {
	k, iv, ok, err := s.cached(fileID, path, info)
	if err != nil || ok {
		return iv, err
	}
	if iv, err = s.extract(ctx, path, k.index, k.channels); err != nil {
		return nil, err
	}
	if k.dir != "" {
		_ = writeCache(k.dir, k.size, k.mtime, k.index, iv) // a cache is best effort
	}
	return iv, nil
}

// Cached returns what Speech would without decoding anything: the speech
// kept for this version of the file and its audio track (nil, true
// without audio). ok is false when Speech has to decode the audio.
func (s Source) Cached(fileID int64, path string, info probe.Info) (iv []subsync.Interval, ok bool) {
	_, iv, ok, err := s.cached(fileID, path, info)
	return iv, ok && err == nil
}

// cacheKey is what a kept speech detection must match.
type cacheKey struct {
	dir             string
	size, mtime     int64
	index, channels int
}

func (s Source) cached(fileID int64, path string, info probe.Info) (cacheKey, []subsync.Interval, bool, error) {
	index, channels, ok := AudioTrack(info)
	if !ok {
		return cacheKey{}, nil, true, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return cacheKey{}, nil, false, err
	}
	k := cacheKey{size: st.Size(), mtime: st.ModTime().UnixNano(), index: index, channels: channels}
	if s.CacheDir != nil {
		k.dir = s.CacheDir(fileID)
	}
	if k.dir != "" {
		if iv, ok := readCache(filepath.Join(k.dir, cacheFile), k.size, k.mtime, k.index); ok {
			return k, iv, true, nil
		}
	}
	return k, nil, false, nil
}

func (s Source) extract(ctx context.Context, path string, index, channels int) ([]subsync.Interval, error) {
	cmd := exec.CommandContext(ctx, s.FFmpeg, ffmpegArgs(path, index, channels)...)
	cmd.WaitDelay = 2 * time.Second
	var stderr Tail
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// Background work, like the other analyses: the lowest CPU and I/O
	// priority, so playback and the rest of the host go first.
	lowprio.Process(cmd.Process.Pid)
	iv, derr := Detect(out)
	if derr != nil {
		_ = out.Close()
	}
	werr := cmd.Wait()
	proccost.Done(ctx, cmd, start)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if derr != nil {
		return nil, derr
	}
	if werr != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", werr, strings.TrimSpace(stderr.String()))
	}
	return iv, nil
}

// Tail keeps the last 2 KB written to it.
type Tail struct{ b []byte }

func (t *Tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2048 {
		t.b = t.b[len(t.b)-2048:]
	}
	return len(p), nil
}

func (t *Tail) String() string { return string(bytes.ToValidUTF8(t.b, nil)) }

func readCache(file string, size, mtime int64, track int) ([]subsync.Interval, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	var c speechCache
	if json.Unmarshal(b, &c) != nil || c.Size != size || c.Mtime != mtime ||
		(c.Track != nil && *c.Track != track) {
		return nil, false
	}
	var iv []subsync.Interval
	for _, p := range c.Intervals {
		iv = append(iv, subsync.Interval{Start: time.Duration(p[0]) * time.Millisecond, End: time.Duration(p[1]) * time.Millisecond})
	}
	return iv, true
}

func writeCache(dir string, size, mtime int64, track int, iv []subsync.Interval) error {
	c := speechCache{Size: size, Mtime: mtime, Track: &track, Intervals: [][2]int64{}}
	for _, i := range iv {
		c.Intervals = append(c.Intervals, [2]int64{i.Start.Milliseconds(), i.End.Milliseconds()})
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, cacheFile+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("write cache: %v %v", werr, cerr)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, cacheFile)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
