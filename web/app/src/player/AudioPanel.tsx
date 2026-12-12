// The "Audio & subtitles" panel, like the TV's: one list of audio tracks, one of
// subtitles (with "Off" first), each track its language and a detail line, and
// "Use profile default" when the title has a choice of its own. Choosing keeps
// the panel open; the page decides what a choice does.
import { createUniqueId, For, Show, type JSX } from "solid-js";
import type { AudioTrack, SubtitleTrack } from "@yomiwatch/sdk/api/types";
import { t } from "../i18n";
import { Badge } from "../ui/Badge";
import { Meta } from "../ui/Meta";
import { audioDetail, languageName, subtitleDetail } from "./format";

export const AUDIO_PANEL_ID = "pl-audio";

export interface AudioPanelProps {
  audio: AudioTrack[];
  subtitles: SubtitleTrack[];
  /** The chosen tracks; null subtitle = off; null audio = none known yet. */
  audioIndex: number | null;
  subtitleIndex: number | null;
  onAudio: (index: number) => void;
  onSubtitle: (index: number | null) => void;
  /** Present when the title has its own choice: go back to the profile's tracks. */
  onReset?: () => void;
}

export function AudioPanel(props: AudioPanelProps): JSX.Element {
  return (
    <section class="pl-panel" id={AUDIO_PANEL_ID} aria-labelledby="pl-audio-title">
      <h2 class="pl-panel-title" id="pl-audio-title">
        {t("player.audioSubtitles")}
      </h2>
      <Show when={props.audio.length > 0}>
        <div class="pl-panel-head" id="pl-audio-head">
          {t("player.audio")}
        </div>
        <div class="pl-panel-group" role="radiogroup" aria-labelledby="pl-audio-head">
          <For each={props.audio}>
            {(a) => (
              <Option
                label={languageName(a.language)}
                detail={<Meta lead="none" parts={audioDetail(a)} />}
                chosen={props.audioIndex === a.index}
                onChoose={() => props.onAudio(a.index)}
              />
            )}
          </For>
        </div>
      </Show>
      <div class="pl-panel-head" id="pl-subs-head">
        {t("player.subtitles")}
      </div>
      <div class="pl-panel-group" role="radiogroup" aria-labelledby="pl-subs-head">
        <Option label={t("player.subtitlesOff")} chosen={props.subtitleIndex === null} onChoose={() => props.onSubtitle(null)} />
        <For each={props.subtitles}>
          {(s) => (
            <Option
              label={languageName(s.language)}
              detail={subtitleLine(s)}
              chosen={props.subtitleIndex === s.index}
              onChoose={() => props.onSubtitle(s.index)}
            />
          )}
        </For>
      </div>
      <Show when={props.onReset}>
        {(reset) => (
          <button type="button" class="pl-option pl-option-reset" onClick={() => reset()()}>
            <span class="pl-check" />
            {t("player.tracksProfileDefault")}
          </button>
        )}
      </Show>
    </section>
  );
}

/** A subtitle track's second line: a "Forced" flag as a Badge, else the note or title; undefined for none. */
function subtitleLine(s: SubtitleTrack): JSX.Element | undefined {
  const d = subtitleDetail(s);
  if (d.forced) return <Badge>{d.text}</Badge>;
  return d.text || undefined;
}

/** A track: the language is its name, the detail line its description. */
function Option(props: { label: string; detail?: JSX.Element; chosen: boolean; onChoose: () => void }): JSX.Element {
  const labelId = createUniqueId();
  const detailId = createUniqueId();
  return (
    <button
      type="button"
      role="radio"
      class="pl-option"
      classList={{ "pl-option-on": props.chosen }}
      aria-checked={props.chosen}
      aria-labelledby={labelId}
      aria-describedby={props.detail ? detailId : undefined}
      onClick={() => props.onChoose()}
    >
      <span class="pl-check">
        <Show when={props.chosen}>
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true" data-chosen="">
            <path d="M5 12l5 5 9-10" />
          </svg>
        </Show>
      </span>
      <span class="pl-option-text">
        <span class="pl-option-label" id={labelId}>
          {props.label}
        </span>
        <Show when={props.detail}>
          <span class="pl-option-detail" id={detailId}>
            {props.detail}
          </span>
        </Show>
      </span>
    </button>
  );
}
