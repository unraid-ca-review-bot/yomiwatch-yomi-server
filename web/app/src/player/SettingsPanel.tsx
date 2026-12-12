// The "Settings" panel, like the TV's: Quality (read-only), Subtitle size,
// Subtitle background, Playback speed, Autoplay (a switch), then the playback
// info. Each row is a button that shows its value; a click (or Enter/Space)
// moves to the next value, as OK does on the TV.
import { Show, type JSX } from "solid-js";
import type { Decision } from "@yomiwatch/sdk/api/types";
import type { KeyValueStore } from "@yomiwatch/sdk/storage";
import { t } from "../i18n";
import { Meta } from "../ui/Meta";
import { playbackInfo, speedLabel } from "./format";

export const SETTINGS_PANEL_ID = "pl-settings";

export const SUBTITLE_SIZES = ["small", "normal", "large"] as const;
export type SubtitleSize = (typeof SUBTITLE_SIZES)[number];
export const SUBTITLE_BACKGROUNDS = ["none", "box"] as const;
export type SubtitleBackground = (typeof SUBTITLE_BACKGROUNDS)[number];
export const SPEEDS = [0.75, 1, 1.25, 1.5];

/** Per browser, like the TV per device: stored as yomi.subtitleSize, yomi.subtitleBackground, yomi.autoplay. */
export const KEY_SUBTITLE_SIZE = "subtitleSize";
export const KEY_SUBTITLE_BACKGROUND = "subtitleBackground";
export const KEY_AUTOPLAY = "autoplay";

/** The next value after `v` in `list`, wrapping around. */
export function cycle<T>(list: readonly T[], v: T): T {
  return list[(list.indexOf(v) + 1) % list.length];
}

/** The stored value when it is one of `values`, else `fallback` (an old or broken value). */
function stored<T extends string>(store: KeyValueStore, key: string, values: readonly T[], fallback: T): T {
  const v = store.get(key);
  return values.includes(v as T) ? (v as T) : fallback;
}

export function readSettings(store: KeyValueStore): { subtitleSize: SubtitleSize; subtitleBackground: SubtitleBackground; autoplay: boolean } {
  return {
    subtitleSize: stored(store, KEY_SUBTITLE_SIZE, SUBTITLE_SIZES, "normal"),
    subtitleBackground: stored(store, KEY_SUBTITLE_BACKGROUND, SUBTITLE_BACKGROUNDS, "none"),
    autoplay: store.get(KEY_AUTOPLAY) !== "off",
  };
}

export interface SettingsPanelProps {
  decision: Decision | null;
  subtitleSize: SubtitleSize;
  subtitleBackground: SubtitleBackground;
  speed: number;
  autoplay: boolean;
  onSubtitleSize: (s: SubtitleSize) => void;
  onSubtitleBackground: (b: SubtitleBackground) => void;
  onSpeed: (r: number) => void;
  onAutoplay: (on: boolean) => void;
}

export function SettingsPanel(props: SettingsPanelProps): JSX.Element {
  const info = () => (props.decision ? playbackInfo(props.decision) : null);
  return (
    <section class="pl-panel" id={SETTINGS_PANEL_ID} aria-labelledby="pl-settings-title">
      <h2 class="pl-panel-title" id="pl-settings-title">
        {t("player.settings")}
      </h2>
      <div class="pl-panel-group">
        {/* read-only: says so when the server matched the stream to the connection */}
        <div class="pl-setting pl-setting-static">
          <span class="pl-setting-label">{t("player.quality")}</span>
          <span class="pl-setting-value">
            {props.decision?.quality ? t("player.quality.limited", { height: props.decision.quality.height }) : t("player.quality.original")}
          </span>
        </div>
        <Row
          label={t("player.subtitleSize")}
          value={t(`player.subtitleSize.${props.subtitleSize}`)}
          onStep={() => props.onSubtitleSize(cycle(SUBTITLE_SIZES, props.subtitleSize))}
        />
        <Row
          label={t("player.subtitleBackground")}
          value={t(`player.subtitleBackground.${props.subtitleBackground}`)}
          onStep={() => props.onSubtitleBackground(cycle(SUBTITLE_BACKGROUNDS, props.subtitleBackground))}
        />
        <Row label={t("player.speed")} value={speedLabel(props.speed)} onStep={() => props.onSpeed(cycle(SPEEDS, props.speed))} />
        <button
          type="button"
          role="switch"
          class="pl-setting"
          aria-checked={props.autoplay}
          onClick={() => props.onAutoplay(!props.autoplay)}
        >
          <span class="pl-setting-label">{t("player.autoplay")}</span>
          <span class="pl-switch" classList={{ "pl-switch-on": props.autoplay }} aria-hidden="true">
            <span class="pl-switch-knob" />
          </span>
        </button>
      </div>
      <Show when={info()}>
        {(i) => (
          <div class="pl-info">
            <div class="pl-panel-head">{t("player.info.title")}</div>
            <div class="pl-info-grid">
              <span class="pl-info-key">{t("player.info.method")}</span>
              <span>{i().method}</span>
              <span class="pl-info-key">{t("player.info.video")}</span>
              <Meta parts={i().video} />
              <span class="pl-info-key">{t("player.info.audio")}</span>
              <Meta parts={i().audio} />
              <span class="pl-info-key">{t("player.info.subtitles")}</span>
              <span>{i().subtitles}</span>
            </div>
          </div>
        )}
      </Show>
    </section>
  );
}

/** A setting with a value: its accessible name says both ("Subtitle size: Normal"). */
function Row(props: { label: string; value: string; onStep: () => void }): JSX.Element {
  return (
    <button type="button" class="pl-setting" aria-label={`${props.label}: ${props.value}`} onClick={() => props.onStep()}>
      <span class="pl-setting-label">{props.label}</span>
      <span class="pl-setting-value">{props.value}</span>
      <svg class="pl-chevron" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
        <path d="M9 6l6 6-6 6" />
      </svg>
    </button>
  );
}
