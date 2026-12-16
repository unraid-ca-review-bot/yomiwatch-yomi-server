// Package hw detects which hardware video encoder ffmpeg can use.
package hw

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	renderDevice = "/dev/dri/renderD128"
	probeTimeout = 20 * time.Second
	settingsKey  = "hardware"
)

// Hardware describes the chosen encoder and its capabilities.
type Hardware struct {
	Kind    string `json:"kind"` // "vaapi", "qsv", "nvenc" or "cpu"
	Device  string `json:"device"`
	H264    bool   `json:"h264"`
	HEVC    bool   `json:"hevc"`
	Tonemap bool   `json:"tonemap"`
	// TonemapX: ffmpeg has tonemapx (jellyfin-ffmpeg), a fast CPU tone
	// mapping that is used for HDR10 instead of the hardware one, which
	// makes the picture too dark (see play.videoFilter).
	TonemapX bool `json:"tonemapX"`
	// LowPowerH264/LowPowerHEVC: Intel's low-power encoder (VDENC, -low_power 1)
	// passed its trial for that codec; it is used then. On an i7-12700K it
	// encoded 4K HEVC 35% faster than the default one.
	LowPowerH264 bool    `json:"lowPowerH264"`
	LowPowerHEVC bool    `json:"lowPowerHEVC"`
	Speed4K      float64 `json:"speed4K"` // x realtime, 0 = unknown; the encoder Yomi uses
	// Decode lists what the GPU decodes (VAAPI only): "h264", "hevc",
	// "hevc-main10", "vp9", "av1" (play's video keys), each tried with a
	// small sample.
	Decode []string `json:"decode,omitempty"`
	// OpenCL: tone mapping with tonemap_opencl between VAAPI frames works
	// (needs Intel's OpenCL runtime), so HDR10 can stay on the GPU.
	OpenCL bool `json:"openCL,omitempty"`
	// TestedWith is the Fingerprint the test ran with, TestedAt when: a
	// start with the same fingerprint within a week uses this result.
	TestedWith string    `json:"testedWith,omitempty"`
	TestedAt   time.Time `json:"testedAt,omitzero"`
}

// openCLTrial converts a PQ-tagged test picture on the GPU the way a
// transcode does: VAAPI frames mapped to OpenCL, tonemap_opencl, mapped back
// and encoded with enc.
func openCLTrial(probe func(args ...string) ([]byte, error), device, enc string) bool {
	_, err := probe("-hide_banner", "-v", "error", "-init_hw_device", "vaapi=va:"+device, "-init_hw_device", "opencl=ocl@va",
		"-filter_hw_device", "va", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=0.5",
		"-vf", "format=p010,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,hwupload,"+
			"hwmap=derive_device=opencl,tonemap_opencl=tonemap=bt2390:desat=0:peak=100:format=nv12:t=bt709:m=bt709:p=bt709,"+
			"hwmap=derive_device=vaapi:reverse=1:extra_hw_frames=16",
		"-c:v", enc, "-f", "null", "-")
	return err == nil
}

// Decodes reports whether the GPU decodes key (see Decode).
func (h Hardware) Decodes(key string) bool { return slices.Contains(h.Decode, key) }

// decodeSamples are the samples the decode test makes, with the software
// encoder for each.
var decodeSamples = []struct {
	key, enc string
	args     []string
}{
	{"h264", "libx264", []string{"-pix_fmt", "yuv420p"}},
	{"hevc", "libx265", []string{"-pix_fmt", "yuv420p", "-x265-params", "log-level=error"}},
	{"hevc-main10", "libx265", []string{"-pix_fmt", "yuv420p10le", "-x265-params", "log-level=error"}},
	{"vp9", "libvpx-vp9", []string{"-pix_fmt", "yuv420p"}},
	{"av1", "libsvtav1", []string{"-pix_fmt", "yuv420p"}},
}

// detectDecode tries which samples VAAPI decodes. -hwaccel alone falls back
// to software for a codec the GPU cannot do; hwdownload only takes frames
// from the GPU, so the trial fails then.
func detectDecode(probe func(args ...string) ([]byte, error), encoders, device string) []string {
	dir, err := os.MkdirTemp("", "yomi-hwdecode-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	var out []string
	for _, s := range decodeSamples {
		if !strings.Contains(encoders, " "+s.enc) {
			continue
		}
		sample := filepath.Join(dir, s.key+".mkv")
		args := append([]string{"-hide_banner", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=0.5"}, s.args...)
		if _, err := probe(append(args, "-c:v", s.enc, "-y", sample)...); err != nil {
			continue
		}
		if _, err := probe("-hide_banner", "-v", "error", "-hwaccel", "vaapi", "-hwaccel_device", device,
			"-hwaccel_output_format", "vaapi", "-i", sample, "-vf", "hwdownload,format=nv12|p010", "-f", "null", "-"); err == nil {
			out = append(out, s.key)
		}
	}
	return out
}

// Runner runs a command and returns combined stdout/stderr.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Options make Detect testable.
type Options struct {
	// DeviceExists replaces the check whether a device path exists.
	DeviceExists func(path string) bool
	// ReadFile replaces os.ReadFile (for Fingerprint).
	ReadFile func(path string) ([]byte, error)
	// Now replaces time.Now.
	Now func() time.Time
}

// DefaultRunner really runs the command (ffmpeg writes progress to stderr).
func DefaultRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

var speedRe = regexp.MustCompile(`speed=\s*(\S+)`)

// parseSpeed returns the last speed= value, or 0 for N/A or when missing.
func parseSpeed(out string) float64 {
	m := speedRe.FindAllStringSubmatch(out, -1)
	if len(m) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(m[len(m)-1][1], "x"), 64)
	if err != nil {
		return 0
	}
	return v
}

type candidate struct {
	kind, h264, hevc string
	device           bool
	initArgs         []string
	tonemap          func(filters string) bool
	lowPower         bool // has a low-power mode (-low_power 1) to try
}

var candidates = []candidate{
	{"vaapi", "h264_vaapi", "hevc_vaapi", true,
		[]string{"-vaapi_device", renderDevice, "-vf", "format=nv12,hwupload"},
		func(f string) bool { return strings.Contains(f, "tonemap_vaapi") }, true},
	{"qsv", "h264_qsv", "hevc_qsv", true,
		[]string{"-init_hw_device", "qsv=hw", "-filter_hw_device", "hw", "-vf", "format=nv12,hwupload=extra_hw_frames=64"},
		// vpp_qsv can tone map since ffmpeg 6 (jellyfin-ffmpeg 7 in the container).
		func(f string) bool { return strings.Contains(f, "vpp_qsv") }, true},
	{"nvenc", "h264_nvenc", "hevc_nvenc", false, nil,
		func(f string) bool { return strings.Contains(f, "tonemap_cuda") || strings.Contains(f, "libplacebo") }, false},
}

// Detect determines the best encoder. Always falls back to cpu; never returns an error.
func Detect(ctx context.Context, ffmpeg string, run Runner, opts ...Options) Hardware {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	o = o.withDefaults()
	h := detectHardware(ctx, ffmpeg, run, o)
	h.TestedWith, h.TestedAt = Fingerprint(ctx, ffmpeg, run, o), o.Now()
	return h
}

func detectHardware(ctx context.Context, ffmpeg string, run Runner, opts ...Options) Hardware {
	exists := fileExists
	if len(opts) > 0 && opts[0].DeviceExists != nil {
		exists = opts[0].DeviceExists
	}
	probe := func(args ...string) ([]byte, error) {
		c, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		return run(c, ffmpeg, args...)
	}
	trial := func(init []string, enc string, extra ...string) ([]byte, error) {
		args := []string{"-hide_banner", "-f", "lavfi", "-i", "testsrc2=size=3840x2160:rate=30:duration=2"}
		args = append(args, init...)
		args = append(args, extra...)
		args = append(args, "-c:v", enc, "-f", "null", "-")
		return probe(args...)
	}

	encOut, _ := probe("-hide_banner", "-encoders")
	filOut, _ := probe("-hide_banner", "-filters")
	encoders, filters := string(encOut), string(filOut)
	tonemapX := strings.Contains(filters, "tonemapx")

	for _, c := range candidates {
		if !strings.Contains(encoders, c.h264) || (c.device && !exists(renderDevice)) {
			continue
		}
		out, err := trial(c.initArgs, c.h264)
		if err != nil {
			continue
		}
		h := Hardware{Kind: c.kind, H264: true, Speed4K: parseSpeed(string(out)), Tonemap: c.tonemap(filters), TonemapX: tonemapX}
		if c.device {
			h.Device = renderDevice
		}
		if c.lowPower {
			if lp, err := trial(c.initArgs, c.h264, "-low_power", "1"); err == nil {
				h.LowPowerH264, h.Speed4K = true, parseSpeed(string(lp))
			}
		}
		if c.kind == "vaapi" {
			h.Decode = detectDecode(probe, encoders, renderDevice)
			h.OpenCL = openCLTrial(probe, renderDevice, c.h264)
		}
		if strings.Contains(encoders, c.hevc) {
			_, herr := trial(c.initArgs, c.hevc)
			h.HEVC = herr == nil
			if h.HEVC && c.lowPower {
				_, lerr := trial(c.initArgs, c.hevc, "-low_power", "1")
				h.LowPowerHEVC = lerr == nil
			}
		}
		return h
	}

	h := Hardware{
		Kind:     "cpu",
		H264:     strings.Contains(encoders, "libx264"),
		HEVC:     strings.Contains(encoders, "libx265"),
		Tonemap:  strings.Contains(filters, "zscale") && strings.Contains(filters, "tonemap"),
		TonemapX: tonemapX,
	}
	if h.H264 {
		if out, err := trial(nil, "libx264", "-preset", "veryfast"); err == nil {
			h.Speed4K = parseSpeed(string(out))
		}
	}
	return h
}

// Save stores h as JSON in settings under "hardware".
func Save(ctx context.Context, d *sql.DB, h Hardware) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingsKey, string(b))
	return err
}

// Load reads the stored hardware; ok=false if nothing is stored.
func Load(ctx context.Context, d *sql.DB) (Hardware, bool, error) {
	var v string
	err := d.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingsKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return Hardware{}, false, nil
	}
	if err != nil {
		return Hardware{}, false, err
	}
	var h Hardware
	if err := json.Unmarshal([]byte(v), &h); err != nil {
		return Hardware{}, false, err
	}
	return h, true, nil
}
