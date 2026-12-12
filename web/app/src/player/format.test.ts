import { describe, expect, it } from "vitest";
import type { Decision } from "@yomiwatch/sdk/api/types";
import { audioDetail, audioLabel, playbackInfo, speedLabel, subtitleDetail } from "./format";

describe("format", () => {
  it("audio: channels and codec", () => {
    expect(audioDetail({ index: 1, codec: "eac3", language: "en", channels: 6, default: true })).toEqual(["5.1", "Dolby Digital Plus"]);
    expect(audioDetail({ index: 1, codec: "aac", language: "en", channels: 2, default: true })).toEqual(["Stereo", "AAC"]);
    expect(audioDetail({ index: 1, codec: "weird", language: "en", channels: 3, default: true })).toEqual(["3 channels", "WEIRD"]);
    expect(audioLabel({ index: 1, codec: "aac", language: "nl", channels: 6, default: true })).toBe("Dutch 5.1");
    expect(audioLabel({ index: 1, codec: "aac", language: "en", channels: 2, default: true })).toBe("English stereo");
    expect(audioLabel({ index: 1, codec: "aac", language: "en", channels: 1, default: true })).toBe("English mono");
  });

  it("subtitles: image note, title, a forced flag or nothing", () => {
    const s = { index: 2, codec: "subrip", language: "en", image: false, default: false, forced: false };
    expect(subtitleDetail(s)).toEqual({ text: "" });
    expect(subtitleDetail({ ...s, forced: true })).toEqual({ text: "Forced", forced: true });
    expect(subtitleDetail({ ...s, title: "SDH", forced: true })).toEqual({ text: "SDH" });
    expect(subtitleDetail({ ...s, image: true, title: "SDH" })).toEqual({ text: "Image subtitles. The video will be transcoded." });
  });

  it("playback info", () => {
    const d: Decision = {
      method: "video",
      videoCodec: "hevc",
      audioCodec: "copy",
      audioIndex: 1,
      audioChannels: 6,
      subtitle: "burnIn",
      subtitleIndex: 4,
      warnings: [],
    };
    expect(playbackInfo(d)).toEqual({ method: "Video converted by the server", video: ["HEVC", "Transcoded"], audio: ["Original"], subtitles: "Burned in" });
    expect(playbackInfo({ ...d, videoCodec: "h264", audioCodec: "eac3", subtitle: "" })).toMatchObject({ video: ["H.264", "Transcoded"], audio: ["E-AC-3", "5.1"], subtitles: "Off" });
  });

  it("speed", () => {
    expect(speedLabel(1)).toBe("1×");
    expect(speedLabel(1.25)).toBe("1.25×");
  });
});
