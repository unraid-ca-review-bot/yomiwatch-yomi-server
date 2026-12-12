// The Next-episode card, like the TV's: bottom right, the next episode's still
// (blurred when a spoiler), S · E, its title and the "Next episode" button. With
// autoplay the button fills up from the left; full = the next episode.
import { Show, type JSX } from "solid-js";
import type { Item } from "@yomiwatch/sdk/api/types";
import { t } from "../i18n";

/** Autoplay: the Next episode button fills over this many seconds, then the next episode starts. */
export const AUTOPLAY_COUNTDOWN_S = 10;

/** The autoplay fill: progress 0…1 and whether it moves. A new object restarts the CSS animation there. */
export interface NextFill {
  progress: number;
  running: boolean;
}

export interface NextEpisodeProps {
  item: Item;
  stillUrl: string | null;
  /** A spoiler ("hide spoilers"): the still shows blurred. */
  spoiler?: boolean;
  /** The autoplay fill; null = no countdown (autoplay off, or not yet). */
  fill: NextFill | null;
  onPlay: () => void;
}

export function NextEpisode(props: NextEpisodeProps): JSX.Element {
  const e = () => props.item;
  const title = () => e().title || t("player.episode", { n: e().episode ?? "" });
  const se = () => [e().season != null ? `S${e().season}` : "", e().episode != null ? `E${e().episode}` : ""].filter(Boolean).join(" · ");
  const label = () => t("player.next");
  return (
    <div class="pl-nextcard" data-testid="pl-nextcard">
      <div class="pl-nextcard-still" classList={{ "pl-nextcard-still--spoiler": !!props.spoiler }}>
        <Show when={props.stillUrl}>{(url) => <img src={url()} alt="" />}</Show>
      </div>
      <Show when={se()}>
        <div class="pl-nextcard-se">{se()}</div>
      </Show>
      <div class="pl-nextcard-title">{title()}</div>
      <button type="button" class="pl-nextcard-button" onClick={() => props.onPlay()}>
        {label()}
        {/*
          The fill: a white layer with dark text revealed from the left by a CSS animation (transforms
          only, no per-frame JS). Keyed on the fill object: each run/pause starts a fresh animation at
          -progress × duration. Set through the CSSOM as custom properties: the CSP allows no style attribute.
        */}
        <Show when={props.fill} keyed>
          {(f) => (
            <span
              class="pl-nextcard-fill"
              aria-hidden="true"
              ref={(el) => {
                el.style.setProperty("--pl-fill-duration", `${AUTOPLAY_COUNTDOWN_S}s`);
                el.style.setProperty("--pl-fill-delay", `${-Math.min(1, Math.max(0, f.progress)) * AUTOPLAY_COUNTDOWN_S || 0}s`);
                el.style.setProperty("--pl-fill-state", f.running ? "running" : "paused");
              }}
            >
              <span class="pl-nextcard-fill-text">{label()}</span>
            </span>
          )}
        </Show>
      </button>
    </div>
  );
}
