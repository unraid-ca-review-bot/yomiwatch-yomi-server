package hw

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func fakeEnv(version string, files map[string]string, dev bool) (Runner, Options) {
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "-version") {
			return []byte(version + "\nbuilt with gcc 12\n"), nil
		}
		return nil, errors.New("exit status 1")
	}
	return run, Options{
		DeviceExists: func(string) bool { return dev },
		ReadFile: func(p string) ([]byte, error) {
			if v, ok := files[p]; ok {
				return []byte(v + "\n"), nil
			}
			return nil, errors.New("no such file")
		},
	}
}

// The fingerprint is what the test result depends on: the test itself,
// ffmpeg, the kernel and the GPU at the render node. Each change gives
// another fingerprint.
func TestFingerprint(t *testing.T) {
	files := map[string]string{
		"/proc/sys/kernel/osrelease":              "6.12.24-Unraid",
		"/sys/class/drm/renderD128/device/vendor": "0x8086",
		"/sys/class/drm/renderD128/device/device": "0x4680",
	}
	fp := func(version string, f map[string]string, dev bool) string {
		run, o := fakeEnv(version, f, dev)
		return Fingerprint(context.Background(), "ffmpeg", run, o)
	}
	base := fp("ffmpeg version 7.1.4-Jellyfin", files, true)
	for _, want := range []string{"7.1.4-Jellyfin", "6.12.24-Unraid", "0x8086:0x4680"} {
		if !strings.Contains(base, want) {
			t.Errorf("%q lacks %q", base, want)
		}
	}
	if fp("ffmpeg version 7.1.4-Jellyfin", files, true) != base {
		t.Error("not stable")
	}
	kernel := map[string]string{}
	for k, v := range files {
		kernel[k] = v
	}
	kernel["/proc/sys/kernel/osrelease"] = "6.12.30-Unraid"
	gpu := map[string]string{}
	for k, v := range files {
		gpu[k] = v
	}
	gpu["/sys/class/drm/renderD128/device/device"] = "0xa780"
	for name, other := range map[string]string{
		"ffmpeg": fp("ffmpeg version 7.1.5-Jellyfin", files, true),
		"kernel": fp("ffmpeg version 7.1.4-Jellyfin", kernel, true),
		"gpu":    fp("ffmpeg version 7.1.4-Jellyfin", gpu, true),
		"no dev": fp("ffmpeg version 7.1.4-Jellyfin", files, false),
	} {
		if other == base {
			t.Errorf("%s change gives the same fingerprint %q", name, base)
		}
	}
}

// Detect records its fingerprint and time with the result.
func TestDetectRecordsFingerprint(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	f := fake{encoders: " V libx264\n", trials: map[string]string{"libx264": "speed=1x"}}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "-version") {
			return []byte("ffmpeg version 7.1.4-Jellyfin\n"), nil
		}
		return f.run(ctx, name, args...)
	}
	h := Detect(context.Background(), "ffmpeg", run, Options{DeviceExists: func(string) bool { return false },
		ReadFile: func(string) ([]byte, error) { return nil, errors.New("none") }, Now: func() time.Time { return now }})
	if !strings.Contains(h.TestedWith, "7.1.4-Jellyfin") || !h.TestedAt.Equal(now) {
		t.Fatalf("%+v", h)
	}
}

// The stored result is used when nothing it depends on changed and it is
// less than a week old; otherwise the hardware is tested again.
func TestStillValid(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	h := Hardware{Kind: "vaapi", TestedWith: "fp", TestedAt: now.Add(-6 * 24 * time.Hour)}
	if !h.StillValid("fp", now) {
		t.Error("unchanged and recent: valid")
	}
	if h.StillValid("other", now) {
		t.Error("another fingerprint: test again")
	}
	if h.StillValid("", now) {
		t.Error("no fingerprint: test again")
	}
	old := h
	old.TestedAt = now.Add(-8 * 24 * time.Hour)
	if old.StillValid("fp", now) {
		t.Error("older than a week: test again")
	}
	if (Hardware{Kind: "vaapi"}).StillValid("fp", now) {
		t.Error("stored before fingerprints: test again")
	}
}
