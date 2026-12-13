// Settings → Segments: the sources of intro, recap and credits timestamps
// (the chapters in the file, audio analysis and the segment providers added), on or off and
// in the order they are used, with how many files have segments. One Save
// bar: the order and source switches go with PUT /segments/sources, the
// two kinds (movies, series) with PUT /settings. Adding and
// setting up providers is done under Settings → Providers (linked here).
import { A } from "@solidjs/router";
import { createSignal, createUniqueId, onMount, Show } from "solid-js";
import { api, ApiError, toApiError } from "../../api/client";
import type { SegmentSource, SegmentStatus, SubtitleProvider } from "../../api/types";
import Button from "../../components/Button";
import ErrorText from "../../components/ErrorText";
import ProviderList from "../../components/ProviderList";
import Switch from "../../components/Switch";
import { errorText, lang, t } from "../../i18n";
import { segmentSourceLabel } from "../../segmentSource";
import { createSettingsForm } from "../../settingsForm";
import SettingsPage, { createPageFocus, createSaveErrors } from "./SettingsPage";

/** The PUT /settings body of this page: only the fields that changed. */
interface SegmentChanges {
  segmentMovies?: boolean;
  segmentSeries?: boolean;
}

export default function Segments() {
  const [movies, setMovies] = createSignal(true);
  const [series, setSeries] = createSignal(true);
  const moviesId = createUniqueId();
  const seriesId = createUniqueId();
  const hintId = createUniqueId();
  const [sources, setSources] = createSignal<SegmentSource[]>();
  const [sourcesError, setSourcesError] = createSignal<ApiError>();
  const [order, setOrder] = createSignal<string[]>([]);
  const [enabled, setEnabled] = createSignal<Record<string, boolean>>({});
  const [status, setStatus] = createSignal<SegmentStatus>();
  const focus = createPageFocus();

  function reset() {
    const list = sources() ?? [];
    setOrder(list.map((s) => s.id));
    setEnabled(Object.fromEntries(list.map((s) => [s.id, s.enabled])));
  }

  /** The switches that differ from the saved ones. */
  function changedSwitches(): Record<string, boolean> {
    const out: Record<string, boolean> = {};
    for (const s of sources() ?? []) {
      const on = enabled()[s.id] ?? s.enabled;
      if (on !== s.enabled) out[s.id] = on;
    }
    return out;
  }

  const dirty = () => {
    const list = sources();
    if (!list) return false;
    return order().join() !== list.map((s) => s.id).join() || Object.keys(changedSwitches()).length > 0;
  };

  const form = createSettingsForm<SegmentChanges>({
    fill(s) {
      setMovies(s.segmentMovies !== false);
      setSeries(s.segmentSeries !== false);
    },
    changes(s) {
      const c: SegmentChanges = {};
      if (movies() !== (s.segmentMovies !== false)) c.segmentMovies = movies();
      if (series() !== (s.segmentSeries !== false)) c.segmentSeries = series();
      return c;
    },
    onSaved: () => void loadStatus(),
    focusAfterDiscard: focus.afterDiscard,
    extra: {
      dirty,
      async save() {
        setSources(await api<SegmentSource[]>("PUT", "/segments/sources", { order: order(), enabled: changedSwitches() }));
        reset();
        void loadStatus();
      },
      discard: reset,
    },
  });
  const errors = createSaveErrors(form, {}, () => false);

  async function loadSources() {
    setSourcesError(undefined);
    try {
      setSources(await api<SegmentSource[]>("GET", "/segments/sources"));
      reset();
    } catch (e) {
      setSourcesError(toApiError(e));
    }
  }

  async function loadStatus() {
    try {
      setStatus(await api<SegmentStatus>("GET", "/segments/status"));
    } catch {
      setStatus(undefined); // segments_off (no segment worker): the status stays away
    }
  }

  onMount(() => {
    void loadSources();
    void loadStatus();
  });

  const audio = () => sources()?.find((s) => s.id === "audio");

  /** A source in the shape of the provider list's rows, with the switch as typed; a source that is not available shows off. */
  const provider = (id: string): SubtitleProvider => {
    const s = sources()!.find((x) => x.id === id)!;
    const available = s.available !== false;
    return { id, name: segmentSourceLabel(s.id, s.name), enabled: (enabled()[id] ?? s.enabled) && available, available, configured: true, quota: false, remaining: null };
  };

  function move(id: string, by: -1 | 1) {
    const ids = [...order()];
    const i = ids.indexOf(id);
    const j = i + by;
    if (i < 0 || j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    setOrder(ids);
  }

  const number = (n: number) => n.toLocaleString(lang());
  const countsText = () => {
    const st = status();
    if (!st) return undefined;
    if (!st.enabled) return t("segments.notLooking");
    const n = number(st.withSegments);
    const total = number(st.files);
    return st.queued > 0 ? t("segments.countsWaiting", { n, total, queued: number(st.queued) }) : t("segments.counts", { n, total });
  };
  const audioCountsText = () => {
    const st = status();
    if (!st || !st.audioAvailable || !series() || st.audioTotal === 0 || !(enabled().audio ?? audio()?.enabled)) return undefined;
    return t("segments.audioCounts", { n: number(st.audioChecked), total: number(st.audioTotal) });
  };
  const stoppedText = () => {
    const until = status()?.stoppedUntil;
    if (!until) return undefined;
    // The time of day; with the date when that is not today.
    const at = new Date(until * 1000);
    const today = at.toDateString() === new Date().toDateString();
    const when = new Intl.DateTimeFormat(lang(), today ? { timeStyle: "short" } : { dateStyle: "medium", timeStyle: "short" }).format(at);
    return t("segments.stopped", { when });
  };

  return (
    <SettingsPage section="segments" form={form} focus={focus} barError={errors.bar()}>
      {() => (
        <>
          <section class="card" aria-labelledby="settings-seg-kinds">
            <h2 id="settings-seg-kinds">{t("segments.kinds")}</h2>
            <div class="settings-row">
              <Switch id={moviesId} labelledBy={`${moviesId}-text`} describedBy={hintId} checked={movies()} onChange={setMovies} />
              <span id={`${moviesId}-text`}>{t("segments.kindMovies")}</span>
            </div>
            <div class="settings-row">
              <Switch id={seriesId} labelledBy={`${seriesId}-text`} describedBy={hintId} checked={series()} onChange={setSeries} />
              <span id={`${seriesId}-text`}>{t("segments.kindSeries")}</span>
            </div>
            <p class="settings-note" id={hintId}>
              {t("segments.kindsHint")}
            </p>
          </section>

          <section class="card" aria-labelledby="settings-seg-sources">
            <h2 id="settings-seg-sources">{t("segments.sources")}</h2>
            <p class="settings-note">{t("segments.intro")}</p>
            <Show when={sourcesError()}>
              {(e) => (
                <div class="form-actions">
                  <ErrorText>{errorText(e())}</ErrorText>
                  <Button size="sm" onClick={() => void loadSources()}>
                    {t("common.retry")}
                  </Button>
                </div>
              )}
            </Show>
            <Show when={sources()}>
              {(list) => (
                <Show when={list().length > 0} fallback={<p class="field-hint">{t("segments.none")}</p>}>
                  <ProviderList
                    order={order()}
                    provider={provider}
                    onToggle={(id, on) => setEnabled({ ...enabled(), [id]: on })}
                    onMove={move}
                  />
                </Show>
              )}
            </Show>
            <Show when={audio()}>
              <p class="field-hint">{t("segments.audioHint")}</p>
            </Show>
            <p class="settings-note">
              <A href="/settings/providers">{t("providers.manage")}</A>
            </p>
          </section>

          <Show when={status()}>
            <section class="card" aria-labelledby="settings-seg-status">
              <h2 id="settings-seg-status">{t("segments.status")}</h2>
              <p class="settings-note" role="status">
                {countsText()}
              </p>
              <Show when={audioCountsText()}>{(txt) => <p class="settings-note">{txt()}</p>}</Show>
              <Show when={stoppedText()}>{(txt) => <p class="settings-note">{txt()}</p>}</Show>
            </section>
          </Show>
        </>
      )}
    </SettingsPage>
  );
}
