// The Files block of a movie: per file a card. The file the TV plays (or the
// first when none does) is open: file name and folder, a "Plays on TV" chip,
// and the same details as an episode's panel (FileFacts), or the problem that
// keeps it from playing. The other files are
// collapsed to one line with a Show tracks / Hide tracks toggle.
import { createSignal, createUniqueId, For, Show } from "solid-js";
import type { TitleFile } from "../api/types";
import { t } from "../i18n";
import { formatDuration, formatSize, languageName, mainFile, pictureParts, videoCodecName } from "../titleFormat";
import type { SubtitleActions } from "../subtitleActions";
import Badge from "./Badge";
import Icon from "./Icon";
import Meta from "./Meta";
import FileFacts from "./FileFacts";

/** "/media/films/Dune.mkv" -> { name: "Dune.mkv", folder: "/media/films/" }. */
export function splitPath(path: string): { name: string; folder: string } {
  const i = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  return { name: path.slice(i + 1), folder: path.slice(0, i + 1) };
}

function FileCard(props: { file: TitleFile; open: boolean; wanted: string[]; actions?: SubtitleActions; busy?: boolean }) {
  const [open, setOpen] = createSignal(props.open);
  const id = createUniqueId();
  const f = () => props.file;
  const path = () => splitPath(f().path);
  const audioLanguages = () => [...new Set(f().audio.map((a) => languageName(a.language)))].join(", ");
  const picture = () => pictureParts(f().video);
  const summary = () => [
    picture()?.size,
    picture()?.hdr && <Badge>{picture()!.hdr}</Badge>,
    videoCodecName(f().videoCodec),
    f().durationS > 0 && formatDuration(f().durationS),
    formatSize(f().size),
    audioLanguages(),
  ];
  return (
    <li class="title-file" classList={{ "title-file-open": open() }}>
      <div class="title-file-head">
        <div class="title-file-names">
          <span class="title-file-name">{path().name}</span>
          <span class="title-file-folder">{path().folder}</span>
          <Show when={!open()}>
            <Meta class="title-file-summary" parts={summary()} />
          </Show>
        </div>
        <Show when={f().playable}>
          <span class="title-chip">
            <Icon name="tv" size={14} />
            {t("title.playable")}
          </span>
        </Show>
        <Show when={!props.open}>
          <button type="button" class="title-toggle" aria-expanded={open()} aria-controls={id} onClick={() => setOpen(!open())}>
            {open() ? t("title.hideTracks") : t("title.showTracks")}
            <Icon name="chevronDown" size={14} class="title-toggle-icon" />
          </button>
        </Show>
      </div>
      <Show when={open()}>
        <div id={id} class="title-file-detail">
          <FileFacts file={f()} wanted={props.wanted} actions={props.actions} busy={props.busy} />
        </div>
      </Show>
    </li>
  );
}

export default function TitleFiles(props: { files: TitleFile[]; wanted?: string[]; actions?: SubtitleActions; busy?: boolean }) {
  const main = () => mainFile(props.files);
  return (
    <ul class="title-files">
      <For each={props.files}>{(f) => <FileCard file={f} open={f === main()} wanted={props.wanted ?? []} actions={props.actions} busy={props.busy} />}</For>
    </ul>
  );
}
