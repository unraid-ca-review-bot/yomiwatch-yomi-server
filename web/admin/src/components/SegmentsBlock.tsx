// The Segments block of a played file: the segments the TV uses (kind, time
// range, source, and whether it skips by itself or asks), then one line per
// source with what it found. Parts go through Meta, flags are Badges.
import { For, Show } from "solid-js";
import type { FileSegments, SegmentKind, SegmentRow, SegmentSourceReport } from "../api/types";
import { serverNow } from "../clock";
import { relativeTime } from "../events";
import { t } from "../i18n";
import { segmentSourceLabel } from "../segmentSource";
import Badge from "./Badge";
import Meta from "./Meta";

/** The distinct kinds of the used segments, in start order. */
export function segmentKinds(s: FileSegments | undefined): SegmentKind[] {
  const used = [...(s?.used ?? [])].sort((a, b) => a.startS - b.startS);
  return [...new Set(used.map((u) => u.kind))];
}

function clock(sec: number): string {
  const s = Math.max(0, Math.round(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

function range(startS: number, endS: number | null): string {
  return `${clock(startS)} – ${endS === null ? t("title.segments.end") : clock(endS)}`;
}

export function kindLabel(kind: SegmentKind): string {
  return t(`title.segments.kind.${kind}`);
}

function SourceLine(props: { source: SegmentSourceReport }) {
  const s = () => props.source;
  const status = () => {
    if (!s().enabled) return t("title.segments.off");
    switch (s().result) {
      case null:
        return t("title.segments.notLooked");
      case "not_found":
        return t("title.segments.notFound");
      case "gone":
        return t("title.segments.gone");
      case "error":
        return t("title.segments.error");
      default:
        return "";
    }
  };
  const when = () => (s().enabled && s().result !== null && s().checkedAt ? relativeTime(s().checkedAt!, serverNow()) : "");
  // Only a source that found something has rows; the others say why not.
  const rows = (): SegmentRow[] => (status() === "" ? s().segments : []);
  return (
    <li class="segments-source-group">
      <div class="segments-source">
        <Meta lead parts={[segmentSourceLabel(s().id, s().name), status(), when()]} />
      </div>
      <For each={rows()}>
        {(r) => (
          <div class="segments-source-row">
            <Meta
              parts={[
                kindLabel(r.kind),
                range(r.startS, r.endS),
                !r.certain && <Badge>{t("title.segments.unsure")}</Badge>,
                // A time that does not fit is not used either: say only that.
                r.fits && !r.used && <Badge>{t("title.segments.unused")}</Badge>,
                !r.fits && <Badge>{t("title.segments.noFit")}</Badge>,
              ]}
            />
          </div>
        )}
      </For>
    </li>
  );
}

export default function SegmentsBlock(props: { segments: FileSegments }) {
  const name = (id: string) => {
    const s = props.segments.sources.find((x) => x.id === id);
    return s ? segmentSourceLabel(s.id, s.name) : id;
  };
  return (
    <div class="title-tracks-col segments-block">
      <h3>{t("title.segments")}</h3>
      <Show when={props.segments.used.length > 0} fallback={<p class="title-tracks-none">{t("title.segments.none")}</p>}>
        <ul class="segments-used">
          <For each={props.segments.used}>
            {(u) => (
              <li>
                <Meta
                  lead
                  parts={[
                    kindLabel(u.kind),
                    range(u.startS, u.endS),
                    name(u.source),
                    <Badge>{t(u.auto ? "title.segments.auto" : "title.segments.asks")}</Badge>,
                  ]}
                />
              </li>
            )}
          </For>
        </ul>
      </Show>
      <ul class="segments-sources">
        <For each={props.segments.sources}>{(s) => <SourceLine source={s} />}</For>
      </ul>
    </div>
  );
}
