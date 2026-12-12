// Labels for the player's panels and the title page's track list: track names,
// their detail lines, the playback info and the speed. The same texts as the TV app.
import type { AudioTrack, Decision, SubtitleTrack } from "@yomiwatch/sdk/api/types";
import { lang, t } from "../i18n";

type DisplayNamesCtor = new (l: string[], o: { type: "language" }) => { of(code: string): string | undefined };

/** "English" for "eng"/"en"; the code itself when the name is unknown. */
export function languageName(code: string | undefined): string {
  if (!code) return t("player.unknownLanguage");
  const DisplayNames = (Intl as unknown as { DisplayNames?: DisplayNamesCtor }).DisplayNames;
  try {
    const name = DisplayNames ? new DisplayNames([lang()], { type: "language" }).of(code) : undefined;
    if (name && name !== code && name !== "root") return name.charAt(0).toLocaleUpperCase() + name.slice(1);
  } catch {
    /* an invalid code: show it as is */
  }
  return code;
}

export function channelsLabel(n: number): string {
  if (n === 1) return t("player.channels.mono");
  if (n === 2) return t("player.channels.stereo");
  if (n === 6) return "5.1";
  if (n === 8) return "7.1";
  return t("player.channels.n", { n });
}

const CODECS: Record<string, string> = {
  eac3: "Dolby Digital Plus",
  ac3: "Dolby Digital",
  truehd: "Dolby TrueHD",
  dts: "DTS",
  aac: "AAC",
  flac: "FLAC",
  opus: "Opus",
  mp3: "MP3",
  vorbis: "Vorbis",
};

export function codecLabel(codec: string): string {
  return CODECS[codec.toLowerCase()] ?? codec.toUpperCase();
}

/** The second line under an audio track's language: `{channels} · {codec}`. */
export function audioDetail(a: AudioTrack): string {
  return [channelsLabel(a.channels), codecLabel(a.codec)].join(" · ");
}

/** The second line under a subtitle track, or "" for none. */
export function subtitleDetail(s: SubtitleTrack): string {
  if (s.image) return t("player.imageSubtitle");
  if (s.title) return s.title;
  if (s.forced) return t("player.forced");
  return "";
}

/** One line for the title page's list: "English 5.1", "English stereo" (the channel word in lowercase there). */
export const audioLabel = (a: AudioTrack) => `${languageName(a.language)} ${channelsLabel(a.channels).toLocaleLowerCase()}`;

/** One line for the title page's list: "Dutch", "Dutch · Forced" or "Dutch · {track title}". */
export function subtitleLabel(s: SubtitleTrack): string {
  const extra = s.title || (s.forced ? t("player.forced") : "");
  return extra ? `${languageName(s.language)} · ${extra}` : languageName(s.language);
}

/** The PLAYBACK INFO lines for a decision. */
export function playbackInfo(d: Decision): { method: string; video: string; audio: string; subtitles: string } {
  const video =
    d.videoCodec === "copy"
      ? t("player.info.original")
      : `${d.videoCodec === "hevc" ? "HEVC" : "H.264"} · ${t("player.info.transcoded")}`;
  const audio =
    d.audioCodec === "copy"
      ? t("player.info.original")
      : `${d.audioCodec === "eac3" ? "E-AC-3" : "AAC"} · ${channelsLabel(d.audioChannels)}`;
  const subtitles =
    d.subtitle === "vtt" ? t("player.info.subText") : d.subtitle === "burnIn" ? t("player.info.subBurnIn") : t("player.info.subOff");
  return { method: t(`player.method.${d.method}`), video, audio, subtitles };
}

/** 0.75× / 1× / 1,25× in the UI language. */
export function speedLabel(r: number): string {
  return `${r.toLocaleString(lang() === "nl" ? "nl-NL" : "en-US")}×`;
}
