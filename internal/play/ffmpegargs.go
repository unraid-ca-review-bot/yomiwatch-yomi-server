package play

import (
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yomiwatch/yomi-server/internal/hw"
)

const (
	keyframeExpr = "expr:gte(t,n_forced*4)"
	// copyDurations gives a copied video packet the time to the next one as
	// its duration. MKV files often store a longer one (83 ms for a 23.976
	// frame before a keyframe); the fMP4 muxer starts the next segment where
	// that duration ends, so its keyframe came out a frame late, on another
	// frame's time, and players dropped a frame at every segment. pts and dts
	// must be given: with duration alone setts sets pts to dts.
	copyDurations = "setts=pts=PTS:dts=DTS:duration=if(gt(NEXT_DTS\\,DTS)\\,NEXT_DTS-DTS\\,DURATION)"
	// TonemapCPUChain converts HDR (PQ/HLG) to SDR bt709 in software (needs
	// ffmpeg's zscale filter).
	TonemapCPUChain = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"
	tonemapVAAPI    = "tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709"
	// tonemapX converts PQ HDR to SDR bt709 with jellyfin-ffmpeg's SIMD
	// tonemapx; the output pixel format follows. Measured on an i7-12700K
	// (UHD 770), 4K HEVC HDR10 to hevc_vaapi: tonemap_vaapi gave half the
	// brightness of the zscale/hable chain and ran at 0.97x realtime,
	// tonemapx about the same brightness as hable at 1.34x (the encoder is
	// the limit) and the zscale chain 0.71x.
	tonemapX   = "tonemapx=tonemap=bt2390:desat=0:peak=100:t=bt709:m=bt709:p=bt709:format="
	tonemapQSV = "vpp_qsv=tonemap=1:format=nv12"
)

// BuildArgs builds the ffmpeg arguments for an fMP4 HLS stream in outDir.
// "vtt" subtitles are not handled here; they are extracted separately.
func BuildArgs(path string, d Decision, startS float64, hwInfo hw.Hardware, outDir string) []string {
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}
	transcode := !d.VideoCopy
	gpu := GPUDecodes(d, hwInfo)
	if transcode {
		switch {
		case gpu && openCLToneMap(d, hwInfo):
			a = append(a, "-init_hw_device", "vaapi=va:"+hwInfo.Device, "-init_hw_device", "opencl=ocl@va", "-filter_hw_device", "ocl",
				"-hwaccel", "vaapi", "-hwaccel_device", "va", "-hwaccel_output_format", "vaapi")
		case gpu:
			a = append(a, "-init_hw_device", "vaapi=va:"+hwInfo.Device, "-filter_hw_device", "va",
				"-hwaccel", "vaapi", "-hwaccel_device", "va", "-hwaccel_output_format", "vaapi")
		case hwInfo.Kind == "vaapi":
			a = append(a, "-vaapi_device", hwInfo.Device)
		case hwInfo.Kind == "qsv":
			a = append(a, "-init_hw_device", "qsv=hw", "-filter_hw_device", "hw")
		}
	}
	if startS > 0 {
		if !transcode {
			// A copied video starts on the keyframe before -ss; converted
			// audio would start exactly at -ss, up to a GOP later. hls.js
			// closes that gap by pulling the audio forward, so it ran seconds
			// ahead for the whole session. Let the audio start at the
			// keyframe too.
			a = append(a, "-noaccurate_seek")
		}
		a = append(a, "-ss", strconv.FormatFloat(math.Round(startS*1000)/1000, 'f', -1, 64))
	}
	// Read no faster than 2x realtime (after a first minute in one go): this
	// keeps the session folder from growing to the whole film in minutes.
	// Requires ffmpeg >= 6.1.
	a = append(a, "-readrate", "2", "-readrate_initial_burst", "60", "-i", path)

	// Video input and filters. When burning in, scaling/tone mapping happens
	// first and only then is the subtitle overlaid, so it is not treated as PQ.
	burnIn := transcode && d.Subtitle == "burnIn" && d.SubtitleIndex >= 0
	var pre, post string
	switch {
	case gpu:
		post = gpuFilter(d, hwInfo)
	case transcode:
		pre, post = videoFilter(d, hwInfo, burnIn)
	}
	if burnIn {
		fc := "[0:V:0][0:" + strconv.Itoa(d.SubtitleIndex) + "]overlay"
		if pre != "" {
			fc = "[0:V:0]" + pre + "[b];[b][0:" + strconv.Itoa(d.SubtitleIndex) + "]overlay"
		}
		if post != "" {
			fc += "," + post
		}
		a = append(a, "-filter_complex", fc+"[v]", "-map", "[v]")
	} else {
		a = append(a, "-map", "0:V:0")
	}
	if d.AudioIndex >= 0 {
		a = append(a, "-map", "0:"+strconv.Itoa(d.AudioIndex))
	} else {
		a = append(a, "-an")
	}
	if transcode && !burnIn {
		if chain := joinFilters(pre, post); chain != "" {
			a = append(a, "-vf", chain)
		}
	}

	// Video encoder.
	hevcOut := false
	if !transcode {
		a = append(a, "-c:v", "copy", "-bsf:v", copyDurations)
		hevcOut = d.SourceVideoCodec == "hevc"
	} else {
		hevc := d.VideoCodec == "hevc"
		bitrate := sourceBitrate(d)
		// A limited session (C5) gets the step's bitrate as target and cap;
		// HEVC keeps the same numbers.
		var capArgs []string
		if d.VideoKbps > 0 {
			k := strconv.Itoa(d.VideoKbps)
			bitrate = k + "k"
			capArgs = []string{"-maxrate", k + "k", "-bufsize", strconv.Itoa(2*d.VideoKbps) + "k"}
		}
		switch hwInfo.Kind {
		case "vaapi", "qsv":
			enc := "h264_" + hwInfo.Kind
			if hevc {
				enc = "hevc_" + hwInfo.Kind
			}
			a = append(a, "-c:v", enc)
			if (hevc && hwInfo.LowPowerHEVC) || (!hevc && hwInfo.LowPowerH264) {
				a = append(a, "-low_power", "1")
			}
			a = append(a, "-b:v", bitrate)
			a = append(a, capArgs...)
			if hwInfo.Kind == "qsv" {
				a = append(a, "-forced_idr", "1")
			}
			hevcOut = hevc
		case "nvenc":
			enc := "h264_nvenc"
			if hevc {
				enc = "hevc_nvenc"
			}
			a = append(a, "-c:v", enc, "-preset", "p4", "-b:v", bitrate)
			a = append(a, capArgs...)
			a = append(a, "-forced-idr", "1")
			hevcOut = hevc
		default:
			// Software: always H.264 (HEVC in software is too slow).
			crf := "21"
			if d.VideoKbps > 0 {
				crf = "23"
			}
			a = append(a, "-c:v", "libx264", "-preset", "veryfast", "-crf", crf)
			a = append(a, capArgs...)
		}
		a = append(a, "-force_key_frames", keyframeExpr)
	}
	if hevcOut {
		a = append(a, "-tag:v", "hvc1")
	}

	// Audio encoder.
	if d.AudioIndex >= 0 {
		switch d.AudioCodec {
		case "eac3":
			a = append(a, "-c:a", "eac3", "-b:a", "640k")
			if d.AudioChannels > 0 {
				a = append(a, "-ac", strconv.Itoa(min(d.AudioChannels, 6)))
			}
		case "aac":
			a = append(a, "-c:a", "aac", "-b:a", "192k")
			if mix := stereoDownmix(d.SourceAudioChannels); mix != "" {
				a = append(a, "-af", mix)
			} else {
				a = append(a, "-ac", "2")
			}
		default:
			a = append(a, "-c:a", "copy")
			if d.SourceAudioCodec == "aac" {
				// AAC from MPEG-TS has ADTS headers, which fMP4 does not
				// take; for other AAC the filter changes nothing.
				a = append(a, "-bsf:a", "aac_adtstoasc")
			}
		}
	}

	return append(a,
		"-f", "hls", "-hls_time", "4", "-hls_segment_type", "fmp4", "-hls_playlist_type", "event",
		"-hls_flags", "temp_file", // write the playlist atomically
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_segment_filename", filepath.Join(outDir, "seg%d.m4s"),
		filepath.Join(outDir, "index.m3u8"))
}

// videoFilter returns the filter chain for a video transcode in two parts:
// pre (scaling in software, tone mapping in software) and post (pixel
// format, upload to the hardware and possibly tone mapping on the
// hardware). A subtitle is burned in between the two; a limited burn-in
// scales at the start of post instead of in pre.
func videoFilter(d Decision, hwInfo hw.Hardware, burnIn bool) (pre, post string) {
	var p, q []string
	hdr := d.SourceHDR != ""
	hwKind := hwInfo.Kind == "vaapi" || hwInfo.Kind == "qsv"
	// PQ goes through tonemapx when ffmpeg has it (brighter and faster than
	// tonemap_vaapi, see tonemapX); otherwise tonemap_vaapi/vpp_qsv, which
	// are aimed at PQ too. HLG and burn-in without tonemapx go through the
	// zscale chain.
	pqX := hdr && hwInfo.TonemapX && d.SourceHDR != "hlg"
	hwTonemap := hdr && hwKind && hwInfo.Tonemap && !burnIn && d.SourceHDR != "hlg" && !pqX
	if d.VideoKbps > 0 {
		// Limited (C5): scale into the step's box for every encoder kind,
		// in software (before hwupload). Only when the source is larger than
		// the box, so it never upscales. With burn-in the scale comes after
		// the overlay: overlay does not resize the subtitle, whose canvas is
		// the source size, so overlaying on a scaled frame would clip it.
		if d.BoxWidth > 0 && d.BoxHeight > 0 && (d.SourceWidth > d.BoxWidth || d.SourceHeight > d.BoxHeight) {
			sc := "scale=w=" + strconv.Itoa(d.BoxWidth) + ":h=" + strconv.Itoa(d.BoxHeight) +
				":force_original_aspect_ratio=decrease:force_divisible_by=2"
			if burnIn {
				q = append(q, sc)
			} else {
				p = append(p, sc)
			}
		}
	} else if !hwKind && hwInfo.Kind != "nvenc" && d.SourceWidth > 1920 {
		p = append(p, "scale=1920:-2")
	}
	switch {
	case pqX && hwKind && !burnIn:
		p = append(p, tonemapX+"nv12") // the format hwupload takes
	case pqX:
		p = append(p, tonemapX+"yuv420p")
	case hdr && !hwTonemap:
		p = append(p, TonemapCPUChain)
	}
	switch hwInfo.Kind {
	case "vaapi":
		if hwTonemap {
			q = append(q, "format=p010,hwupload", tonemapVAAPI)
		} else {
			q = append(q, "format=nv12,hwupload")
		}
	case "qsv":
		if hwTonemap {
			q = append(q, "format=p010,hwupload=extra_hw_frames=64", tonemapQSV)
		} else {
			q = append(q, "format=nv12,hwupload=extra_hw_frames=64")
		}
	default:
		if !hdr { // the tone mapping chain already ends in yuv420p
			q = append(q, "format=yuv420p")
		}
	}
	return strings.Join(p, ","), strings.Join(q, ",")
}

func joinFilters(parts ...string) string {
	var f []string
	for _, p := range parts {
		if p != "" {
			f = append(f, p)
		}
	}
	return strings.Join(f, ",")
}

// stereoDownmix is the filter that mixes 5.1 or 7.1 down to stereo with
// the dialogue in front, as Jellyfin's downmix options do: ffmpeg's own
// downmix (-ac 2) gives the centre channel, where the voices are, 0.707
// next to 1.0 for the front channels and normalizes, so speech gets quiet
// next to music and effects. Here the centre counts in full, the fronts
// 0.707, the surrounds 0.5 and the LFE not; "<" normalizes each side so
// nothing clips. Speech is about 6 dB louder next to the rest than with
// -ac 2. "" for other layouts (ffmpeg's downmix then). The channel order
// is ffmpeg's after decoding: FL FR FC LFE BL BR (SL SR).
func stereoDownmix(channels int) string {
	switch channels {
	case 6:
		return "pan=stereo|c0<c2+0.707*c0+0.5*c4|c1<c2+0.707*c1+0.5*c5"
	case 8:
		return "pan=stereo|c0<c2+0.707*c0+0.5*c4+0.5*c6|c1<c2+0.707*c1+0.5*c5+0.5*c7"
	}
	return ""
}

// sourceBitrate is the bitrate of an unlimited video transcode on a
// hardware encoder (libx264 uses a CRF instead): 8M, 20M above 1920 wide,
// or less when the source has less, as Jellyfin does: the source's video
// bitrate times what the output codec needs next to the source's (H.264
// about 1.5x HEVC, AV1 or VP9; HEVC about 0.7x H.264), at least 1500k.
func sourceBitrate(d Decision) string {
	capK := 8000
	if d.SourceWidth > 1920 {
		capK = 20000
	}
	if d.SourceVideoKbps <= 0 {
		return strconv.Itoa(capK/1000) + "M"
	}
	efficient := func(c string) bool { return c == "hevc" || c == "av1" || c == "vp9" }
	factor := 1.0
	switch {
	case d.VideoCodec == "h264" && efficient(d.SourceVideoCodec):
		factor = 1.5
	case d.VideoCodec == "hevc" && !efficient(d.SourceVideoCodec):
		factor = 0.7
	}
	k := int(float64(d.SourceVideoKbps) * factor)
	if k >= capK {
		return strconv.Itoa(capK/1000) + "M"
	}
	return strconv.Itoa(max(k, 1500)) + "k"
}

// scaledIntoBox reports whether a limited session scales the video down.
func scaledIntoBox(d Decision) bool {
	return d.VideoKbps > 0 && d.BoxWidth > 0 && d.BoxHeight > 0 && (d.SourceWidth > d.BoxWidth || d.SourceHeight > d.BoxHeight)
}

// GPUDecodes reports whether a video transcode decodes on the GPU (VAAPI,
// as Jellyfin does): when the hardware test found the GPU decodes the
// codec, the profile is one GPUs decode (not 10-bit H.264 or HEVC 4:4:4),
// no subtitle is burned in and the frames can stay on the GPU. SDR stays
// there entirely, and HDR10 too with OpenCL (tonemap_opencl: 4K HDR to
// HEVC at 4.07x realtime and 3.8 s CPU per 30 s on a UHD 770). Without it
// HDR10 only when it is scaled down first, because taking 4K frames off
// the GPU for tonemapx was slower than decoding on the CPU (0.64x against
// 1.34x realtime). Not after it failed (NoGPUDecode).
func GPUDecodes(d Decision, h hw.Hardware) bool {
	if d.VideoCopy || d.NoGPUDecode || h.Kind != "vaapi" || (d.Subtitle == "burnIn" && d.SubtitleIndex >= 0) {
		return false
	}
	key := d.SourceVideoCodec
	switch d.SourceVideoCodec {
	case "h264":
		if d.SourceBitDepth > 8 || !slices.Contains([]string{"", "Baseline", "Constrained Baseline", "Main", "High"}, d.SourceVideoProfile) {
			return false
		}
	case "hevc":
		if !slices.Contains([]string{"Main", "Main 10"}, d.SourceVideoProfile) {
			return false
		}
		if d.SourceVideoProfile == "Main 10" || d.SourceBitDepth >= 10 {
			key = "hevc-main10"
		}
	case "vp9":
		if !slices.Contains([]string{"", "Profile 0", "Profile 2"}, d.SourceVideoProfile) {
			return false
		}
	case "av1":
		if !slices.Contains([]string{"", "Main"}, d.SourceVideoProfile) {
			return false
		}
	default:
		return false
	}
	if !h.Decodes(key) {
		return false
	}
	switch d.SourceHDR {
	case "":
		return true
	case "hdr10":
		return h.OpenCL || (h.TonemapX && scaledIntoBox(d))
	}
	return false // HLG and Dolby Vision keep the CPU path
}

// openCLToneMap reports whether a GPU-decoded transcode tone maps with
// OpenCL (HDR10 and the hardware test found it works).
func openCLToneMap(d Decision, h hw.Hardware) bool { return d.SourceHDR == "hdr10" && h.OpenCL }

// tonemapOpenCL tone maps VAAPI frames on the GPU (as Jellyfin does on
// Intel) and hands them back to the VAAPI encoder.
const tonemapOpenCL = "hwmap=derive_device=opencl,tonemap_opencl=tonemap=bt2390:desat=0:peak=100:format=nv12:t=bt709:m=bt709:p=bt709," +
	"hwmap=derive_device=vaapi:reverse=1:extra_hw_frames=16"

// gpuFilter is the -vf of a transcode that decodes on the GPU (see
// GPUDecodes): scaling there, and for HDR10 tone mapping with OpenCL, or
// else tonemapx after downloading the scaled frames.
func gpuFilter(d Decision, h hw.Hardware) string {
	var scale string
	if scaledIntoBox(d) {
		scale = "scale_vaapi=w=" + strconv.Itoa(d.BoxWidth) + ":h=" + strconv.Itoa(d.BoxHeight) +
			":force_original_aspect_ratio=decrease:force_divisible_by=2:"
	}
	switch {
	case d.SourceHDR == "":
		if scale == "" {
			scale = "scale_vaapi="
		}
		return scale + "format=nv12"
	case openCLToneMap(d, h):
		if scale != "" {
			return scale + "format=p010," + tonemapOpenCL
		}
		return tonemapOpenCL
	}
	return scale + "format=p010,hwdownload,format=p010," + tonemapX + "nv12,hwupload"
}
