// The facts of a file's tracks as Meta lines: "English" with a dimmed
// "E-AC-3 5.1", "English" with a dimmed "SRT" and a Forced badge.
import type { AudioTrack, SubtitleTrack } from "../api/types";
import { t } from "../i18n";
import { audioDetail, languageName, subtitleDetail } from "../titleFormat";
import Badge from "./Badge";
import Meta from "./Meta";

/** The picture size with its HDR format as a badge; "–" without video. */
export function AudioMeta(props: { track: AudioTrack }) {
  return <Meta lead parts={[languageName(props.track.language), audioDetail(props.track)]} />;
}

export function SubtitleMeta(props: { track: SubtitleTrack }) {
  return (
    <Meta lead parts={[languageName(props.track.language), subtitleDetail(props.track), props.track.forced && <Badge>{t("title.forced")}</Badge>]} />
  );
}
