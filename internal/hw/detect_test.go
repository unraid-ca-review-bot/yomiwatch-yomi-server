package hw

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/yomiwatch/yomi-server/internal/db"
)

type fake struct {
	encoders, filters string
	// trial output per encoder; missing = trial fails
	trials map[string]string
	// decodes: the samples (decode keys) the GPU decodes
	decodes []string
	openCL  bool // the OpenCL tone mapping trial works
}

func (f fake) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	j := strings.Join(args, " ")
	switch {
	case strings.Contains(j, "-encoders"):
		return []byte(f.encoders), nil
	case strings.Contains(j, "-filters"):
		return []byte(f.filters), nil
	case strings.Contains(j, "tonemap_opencl"):
		if f.openCL {
			return nil, nil
		}
		return []byte("No such device"), errors.New("exit status 1")
	case strings.Contains(j, "testsrc2=size=1280x720"): // a decode sample
		return nil, nil
	case strings.Contains(j, "-hwaccel vaapi"):
		for _, k := range f.decodes {
			if strings.Contains(j, "/"+k+".mkv ") {
				return nil, nil
			}
		}
		return []byte("error"), errors.New("exit status 1")
	}
	// A key "LP:<encoder>" is the trial with -low_power 1; a plain key only
	// the trial without it.
	lp := strings.Contains(j, "-low_power 1")
	for key, out := range f.trials {
		enc, isLP := strings.CutPrefix(key, "LP:")
		if isLP != lp {
			continue
		}
		if strings.Contains(j, "-c:v "+enc+" ") || strings.HasSuffix(j, "-c:v "+enc+" -f null -") {
			return []byte(out), nil
		}
	}
	return []byte("error"), errors.New("exit status 1")
}

func detect(f fake, dev bool) Hardware {
	return Detect(context.Background(), "ffmpeg", f.run, Options{DeviceExists: func(string) bool { return dev }})
}

const allEnc = " V....D h264_vaapi\n V....D hevc_vaapi\n V....D h264_qsv\n V....D hevc_qsv\n V....D h264_nvenc\n V....D hevc_nvenc\n V....D libx264\n V....D libx265\n"

func TestVAAPISuccess(t *testing.T) {
	h := detect(fake{encoders: allEnc, filters: " tonemap_vaapi", trials: map[string]string{
		"h264_vaapi": "frame=1 speed=1.5x\nframe=60 speed=2.3x\n",
		"hevc_vaapi": "speed=1x",
	}}, true)
	if h.Kind != "vaapi" || !h.H264 || !h.HEVC || !h.Tonemap || h.Speed4K != 2.3 || h.Device != "/dev/dri/renderD128" {
		t.Fatalf("%+v", h)
	}
}

func TestVAAPIFailsFallsToQSV(t *testing.T) {
	h := detect(fake{encoders: allEnc, filters: "", trials: map[string]string{"h264_qsv": "speed=3x"}}, true)
	if h.Kind != "qsv" || !h.H264 || h.HEVC || h.Tonemap || h.Speed4K != 3 {
		t.Fatalf("%+v", h)
	}
}

func TestNVENC(t *testing.T) {
	h := detect(fake{encoders: allEnc, filters: " libplacebo", trials: map[string]string{"h264_nvenc": "speed=N/A", "hevc_nvenc": "x"}}, false)
	if h.Kind != "nvenc" || h.Device != "" || !h.HEVC || !h.Tonemap || h.Speed4K != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestCPUFallback(t *testing.T) {
	h := detect(fake{encoders: " V libx264\n V libx265\n", filters: " zscale\n tonemap\n", trials: map[string]string{"libx264": "speed=0.8x"}}, true)
	if h.Kind != "cpu" || !h.H264 || !h.HEVC || !h.Tonemap || h.Speed4K != 0.8 {
		t.Fatalf("%+v", h)
	}
	h = detect(fake{encoders: "", filters: " zscale"}, true)
	if h.Kind != "cpu" || h.H264 || h.HEVC || h.Tonemap {
		t.Fatalf("%+v", h)
	}
}

func TestParseSpeed(t *testing.T) {
	if got := parseSpeed("speed=1.0x\nspeed= 4.25x \n"); got != 4.25 {
		t.Fatal(got)
	}
	if parseSpeed("speed=N/A") != 0 || parseSpeed("") != 0 {
		t.Fatal("expected 0")
	}
}

func TestSaveLoad(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	if _, ok, err := Load(ctx, d); ok || err != nil {
		t.Fatal(ok, err)
	}
	want := Hardware{Kind: "vaapi", Device: "/dev/dri/renderD128", H264: true, Tonemap: true, Speed4K: 2.3, Decode: []string{"h264", "hevc"}}
	if err := Save(ctx, d, want); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, d, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(ctx, d)
	if err != nil || !ok || !reflect.DeepEqual(got, want) {
		t.Fatal(got, ok, err)
	}
}

// BuildArgs tone maps on QSV with vpp_qsv (tonemap since ffmpeg 6), not with tonemap_vaapi.
func TestQSVTonemapNeedsVppQSV(t *testing.T) {
	trials := map[string]string{"h264_qsv": "speed=3x"}
	if h := detect(fake{encoders: allEnc, filters: " vpp_qsv", trials: trials}, true); h.Kind != "qsv" || !h.Tonemap {
		t.Fatalf("with vpp_qsv: %+v", h)
	}
	if h := detect(fake{encoders: allEnc, filters: " tonemap_vaapi", trials: trials}, true); h.Kind != "qsv" || h.Tonemap {
		t.Fatalf("only tonemap_vaapi: %+v", h)
	}
}

// tonemapx (jellyfin-ffmpeg) is found for every kind: a bright, fast CPU
// tone mapping that is used instead of tonemap_vaapi and the zscale chain.
func TestTonemapX(t *testing.T) {
	trials := map[string]string{"h264_vaapi": "speed=2x", "libx264": "speed=1x"}
	if h := detect(fake{encoders: allEnc, filters: " tonemap_vaapi\n tonemapx\n", trials: trials}, true); h.Kind != "vaapi" || !h.TonemapX {
		t.Errorf("vaapi: %+v", h)
	}
	if h := detect(fake{encoders: " V libx264\n", filters: " zscale\n tonemap\n tonemapx\n", trials: trials}, false); h.Kind != "cpu" || !h.TonemapX {
		t.Errorf("cpu: %+v", h)
	}
	if h := detect(fake{encoders: allEnc, filters: " tonemap_vaapi\n tonemap\n", trials: trials}, true); h.TonemapX {
		t.Errorf("without tonemapx: %+v", h)
	}
}

// Intel's low-power encoders (VDENC) are used when their trial works: per
// codec, and the speed is the low-power one.
func TestLowPower(t *testing.T) {
	h := detect(fake{encoders: allEnc, trials: map[string]string{
		"h264_vaapi": "speed=1.3x", "LP:h264_vaapi": "speed=1.8x",
		"hevc_vaapi": "speed=1x", // no low-power HEVC
	}}, true)
	if h.Kind != "vaapi" || !h.LowPowerH264 || h.LowPowerHEVC || !h.HEVC || h.Speed4K != 1.8 {
		t.Fatalf("%+v", h)
	}
	h = detect(fake{encoders: allEnc, trials: map[string]string{"h264_vaapi": "speed=1.3x", "hevc_vaapi": "x", "LP:hevc_vaapi": "x"}}, true)
	if h.LowPowerH264 || !h.LowPowerHEVC || h.Speed4K != 1.3 {
		t.Fatalf("%+v", h)
	}
	// nvenc has no low-power mode: not tried.
	h = detect(fake{encoders: allEnc, trials: map[string]string{"h264_nvenc": "x", "LP:h264_nvenc": "x"}}, false)
	if h.Kind != "nvenc" || h.LowPowerH264 {
		t.Fatalf("%+v", h)
	}
}

// Which codecs the GPU decodes is tried with a small sample per codec made
// by a software encoder (only those ffmpeg has); VAAPI only.
func TestDecodeOnGPU(t *testing.T) {
	enc := allEnc + " V libsvtav1\n V libvpx-vp9\n"
	h := detect(fake{encoders: enc, trials: map[string]string{"h264_vaapi": "x", "hevc_vaapi": "x"},
		decodes: []string{"h264", "hevc", "hevc-main10", "av1"}}, true)
	if h.Kind != "vaapi" || strings.Join(h.Decode, ",") != "h264,hevc,hevc-main10,av1" {
		t.Fatalf("%+v", h)
	}
	// Without the software encoder for a sample, that codec is not tried.
	h = detect(fake{encoders: " V h264_vaapi\n V libx264\n", trials: map[string]string{"h264_vaapi": "x"},
		decodes: []string{"h264", "hevc"}}, true)
	if strings.Join(h.Decode, ",") != "h264" {
		t.Fatalf("%+v", h)
	}
	// Not for another kind.
	h = detect(fake{encoders: enc, trials: map[string]string{"h264_nvenc": "x"}, decodes: []string{"h264"}}, false)
	if h.Kind != "nvenc" || len(h.Decode) != 0 {
		t.Fatalf("%+v", h)
	}
}

// OpenCL tone mapping is tried on VAAPI: GPU upload, tonemap_opencl and back
// to the encoder, as a transcode does it.
func TestOpenCL(t *testing.T) {
	trials := map[string]string{"h264_vaapi": "x"}
	if h := detect(fake{encoders: allEnc, trials: trials, openCL: true}, true); !h.OpenCL {
		t.Errorf("with OpenCL: %+v", h)
	}
	if h := detect(fake{encoders: allEnc, trials: trials}, true); h.OpenCL {
		t.Errorf("without: %+v", h)
	}
	if h := detect(fake{encoders: allEnc, trials: map[string]string{"h264_nvenc": "x"}, openCL: true}, false); h.OpenCL {
		t.Errorf("nvenc: %+v", h)
	}
}
