package hw

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"
)

// testVersion is raised whenever Detect tests something new, so that the
// first start after an update tests the hardware again.
const testVersion = 3

// maxTestAge: a stored result older than this is tested again, so one that
// failed by chance (the GPU busy at that moment) does not stay for good.
const maxTestAge = 7 * 24 * time.Hour

// Fingerprint identifies what the hardware test result depends on: the
// test itself, ffmpeg's version, the kernel and the GPU at the render node
// (its PCI vendor and device ids, or none). A start with the same
// fingerprint uses the stored result instead of testing again.
func Fingerprint(ctx context.Context, ffmpeg string, run Runner, o Options) string {
	o = o.withDefaults()
	version := ""
	c, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if out, err := run(c, ffmpeg, "-hide_banner", "-version"); err == nil {
		version, _, _ = strings.Cut(string(out), "\n")
	}
	read := func(p string) string {
		b, err := o.ReadFile(p)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	gpu := "none"
	if o.DeviceExists(renderDevice) {
		gpu = read("/sys/class/drm/renderD128/device/vendor") + ":" + read("/sys/class/drm/renderD128/device/device")
	}
	return strings.Join([]string{"v" + strconv.Itoa(testVersion), strings.TrimSpace(version), read("/proc/sys/kernel/osrelease"), gpu}, "|")
}

// StillValid reports whether h, stored earlier, can be used without
// testing again: tested with fingerprint fp less than a week before now.
func (h Hardware) StillValid(fp string, now time.Time) bool {
	return fp != "" && h.TestedWith == fp && !h.TestedAt.IsZero() && now.Sub(h.TestedAt) < maxTestAge
}

func (o Options) withDefaults() Options {
	if o.DeviceExists == nil {
		o.DeviceExists = fileExists
	}
	if o.ReadFile == nil {
		o.ReadFile = os.ReadFile
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}
