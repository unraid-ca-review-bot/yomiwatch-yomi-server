// The details of one file, the same for a movie's file card and an episode's
// panel: picture, duration and size, one line per audio and subtitle track,
// the subtitle files, and the segments. A file with a problem shows that.
import { For, Show } from "solid-js";
import type { TitleFile } from "../api/types";
import { t } from "../i18n";
import type { SubtitleActions } from "../subtitleActions";
import { formatDuration, formatSize, pictureParts, videoCodecName } from "../titleFormat";
import Badge from "./Badge";
import Meta from "./Meta";
import SegmentsBlock from "./SegmentsBlock";
import SubtitleList from "./SubtitleList";
import { AudioMeta, SubtitleMeta } from "./TrackMeta";

function Picture(props: { file: TitleFile }) {
  const p = () => pictureParts(props.file.video);
  const codec = () => videoCodecName(props.file.videoCodec);
  return <>{p() || codec() ? <Meta parts={[p()?.size, p()?.hdr && <Badge>{p()!.hdr}</Badge>, codec()]} /> : "–"}</>;
}

export default function FileFacts(props: { file: TitleFile; wanted: string[]; actions?: SubtitleActions; busy?: boolean }) {
  const f = () => props.file;
  return (
    <Show when={f().problem === ""} fallback={<p class="title-file-problem">{t("title.problem", { problem: f().problem })}</p>}>
      <dl class="title-facts-panel title-facts-small">
        <div>
          <dt>{t("title.facts.picture")}</dt>
          <dd>
            <Picture file={f()} />
          </dd>
        </div>
        <div>
          <dt>{t("title.facts.durationSize")}</dt>
          <dd>
            <Meta lead parts={[f().durationS > 0 && formatDuration(f().durationS), formatSize(f().size)]} />
          </dd>
        </div>
        <div>
          <dt>{t("title.audio")}</dt>
          <dd>
            <Show when={f().audio.length > 0} fallback={t("title.none")}>
              <ul class="title-facts-list">
                <For each={f().audio}>
                  {(a) => (
                    <li>
                      <AudioMeta track={a} />
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </dd>
        </div>
        <div>
          <dt>{t("title.subtitles")}</dt>
          <dd>
            <Show when={f().subtitles.length > 0} fallback={t("title.none")}>
              <ul class="title-facts-list">
                <For each={f().subtitles}>
                  {(s) => (
                    <li>
                      <SubtitleMeta track={s} />
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </dd>
        </div>
      </dl>
      <SubtitleList file={f()} wanted={props.wanted} embedded={false} actions={props.actions} busy={props.busy} quiet />
      <Show when={f().segments}>{(seg) => <SegmentsBlock segments={seg()} />}</Show>
    </Show>
  );
}
