import { Show, type JSX } from "solid-js";
import { minutesLeft, progressFraction } from "@yomiwatch/sdk/api/items";
import type { Progress } from "@yomiwatch/sdk/api/types";
import { t } from "../i18n";

/**
 * How far the viewer is, above a Continue watching button (title page, Home): a bar and the time
 * left. Nothing when the item can't be resumed (or its duration is unknown).
 */
export function ResumeProgress(props: { progress: Progress | undefined }): JSX.Element {
  const fraction = () => progressFraction(props.progress);
  return (
    <Show when={fraction() > 0}>
      <div class="resume">
        <progress class="resume-bar" max={1} value={fraction()} aria-hidden="true" />
        <span class="resume-time">{t("detail.minLeft", { min: minutesLeft(props.progress!) })}</span>
      </div>
    </Show>
  );
}
