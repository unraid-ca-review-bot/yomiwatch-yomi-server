import { fireEvent, screen, waitFor } from "@solidjs/testing-library";
import { beforeEach, describe, expect, it } from "vitest";
import type { SegmentSource, SegmentStatus } from "../../api/types";
import { open, srv, useFakeServer } from "./testServer";

useFakeServer();

let sources: SegmentSource[];
let status: SegmentStatus;

beforeEach(() => {
  sources = [
    { id: "chapters", name: "Chapters", enabled: true, available: true }, // the server's English name: shown translated
    { id: "theintrodb", name: "TheIntroDB", enabled: true, available: true },
    { id: "audio", name: "Audio analysis", enabled: true, available: true },
  ];
  status = { enabled: true, files: 1800, withSegments: 1234, queued: 12, running: false, stoppedUntil: 0, audioAvailable: true, audioChecked: 40, audioTotal: 120 };
  srv.routes["GET /segments/sources"] = () => [200, sources];
  srv.routes["PUT /segments/sources"] = (b) => {
    const body = b as { order?: string[]; enabled?: Record<string, boolean> };
    let list = sources.map((s) => ({ ...s, enabled: body.enabled?.[s.id] ?? s.enabled }));
    if (body.order) list = body.order.map((id) => list.find((s) => s.id === id)!);
    sources = list;
    return [200, list];
  };
  srv.routes["GET /segments/status"] = () => [200, status];
});

const names = () => [...document.querySelectorAll(".provider-name")].map((el) => el.textContent);

describe("Segments", () => {
  it("lists the sources in order with switches and the credit", async () => {
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    expect(screen.getByRole("heading", { level: 1, name: "Segments" })).toBeTruthy();
    expect(names()).toEqual(["Chapters in the file", "TheIntroDB", "Audio analysis"]);
    expect(screen.getAllByRole("switch").length).toBe(5); // two kinds, three sources
    expect(screen.queryByText(/Segment timestamps from/)).toBeNull();
  });

  it("saves the order and the switches", async () => {
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    fireEvent.click(screen.getByRole("button", { name: "Move TheIntroDB up" }));
    fireEvent.click(screen.getAllByRole("switch")[3]);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(srv.calls).toContain("PUT /segments/sources"));
    expect(srv.bodies["PUT /segments/sources"]).toEqual({ order: ["theintrodb", "chapters", "audio"], enabled: { chapters: false } });
    await screen.findByText("Settings saved.");
  });

  it("finds segments for movies and series by default", async () => {
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    expect(screen.getByRole("heading", { name: "Find segments" })).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Find segments for movies" }).getAttribute("aria-checked")).toBe("true");
    expect(screen.getByRole("switch", { name: "Find segments for series" }).getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText("Segments already found keep working when you switch a kind off.")).toBeTruthy();
  });

  it("saves only the kind that was switched off", async () => {
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    fireEvent.click(screen.getByRole("switch", { name: "Find segments for movies" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(srv.calls).toContain("PUT /settings"));
    expect(srv.bodies["PUT /settings"]).toEqual({ segmentMovies: false });
    expect(srv.calls).not.toContain("PUT /segments/sources");
    await screen.findByText("Settings saved.");
  });

  it("shows a kind that is stored off as off", async () => {
    srv.settings = { ...srv.settings, segmentSeries: false };
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    expect(screen.getByRole("switch", { name: "Find segments for series" }).getAttribute("aria-checked")).toBe("false");
  });

  it("sends no settings change when only the order changes", async () => {
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    fireEvent.click(screen.getByRole("button", { name: "Move TheIntroDB up" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(srv.calls).toContain("PUT /segments/sources"));
    expect(srv.calls).not.toContain("PUT /settings");
  });

  it("explains audio analysis and counts the episodes checked", async () => {
    open("settings/segments");
    await screen.findByText(/Audio analysis finds intros, recaps and credits/);
    expect(screen.getByText("Audio analysis: 40 of 120 episodes checked")).toBeTruthy();
    expect(screen.queryByText(/ffmpeg has no Chromaprint/)).toBeNull();
    expect((screen.getAllByRole("switch")[4] as HTMLInputElement).disabled).toBe(false);
  });

  it("disables audio analysis without Chromaprint, shows it off and leaves its counts away", async () => {
    sources[2] = { ...sources[2], enabled: true, available: false }; // switched on before ffmpeg lost Chromaprint
    status = { ...status, audioAvailable: false, audioChecked: 0, audioTotal: 0 };
    open("settings/segments");
    await screen.findByText(/Audio analysis finds intros/);
    expect(screen.getByText("Not available in this build")).toBeTruthy();
    expect(screen.queryByText(/ffmpeg has no Chromaprint/)).toBeNull(); // "not available" once
    const sw = screen.getAllByRole("switch")[4];
    expect(sw.hasAttribute("disabled") || sw.getAttribute("aria-disabled") === "true").toBe(true);
    expect(sw.getAttribute("aria-checked") === "true" || (sw as HTMLInputElement).checked === true).toBe(false);
    expect(screen.queryByText(/episodes checked/)).toBeNull();
  });

  it("leaves the audio counts away when audio analysis is switched off", async () => {
    sources[2] = { ...sources[2], enabled: false };
    open("settings/segments");
    await screen.findByText(/1,234 of 1,800/);
    expect(screen.queryByText(/episodes checked/)).toBeNull();
  });

  it("shows the counts and the files waiting", async () => {
    open("settings/segments");
    await screen.findByText("1,234 of 1,800 episodes and movies have segments, 12 still waiting");
    expect(screen.queryByText(/daily limit/)).toBeNull();
  });

  it("says when lookups go on after the daily limit", async () => {
    status = { ...status, queued: 0, stoppedUntil: 1700000000 };
    open("settings/segments");
    await screen.findByText(/TheIntroDB reached its daily limit; lookups go on at/);
    expect(screen.queryByText(/waiting/)).toBeNull();
  });

  it("adds the date when lookups go on another day", async () => {
    const at = Math.floor(Date.now() / 1000) + 2 * 86_400;
    status = { ...status, queued: 0, stoppedUntil: at };
    open("settings/segments");
    const date = new Intl.DateTimeFormat("en", { dateStyle: "medium" }).format(at * 1000);
    const el = await screen.findByText(/lookups go on at/);
    expect(el.textContent).toContain(date);
  });

  it("gives only the time when lookups go on today", async () => {
    const now = new Date();
    const later = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 23, 59).getTime() / 1000;
    status = { ...status, queued: 0, stoppedUntil: Math.floor(later) };
    open("settings/segments");
    const el = await screen.findByText(/lookups go on at/);
    expect(el.textContent).not.toContain(String(now.getFullYear()));
  });

  it("leaves the status away when the server has no segment worker", async () => {
    srv.routes["GET /segments/status"] = () => [409, { error: "off", code: "segments_off" }];
    open("settings/segments");
    await screen.findByText("TheIntroDB");
    expect(screen.queryByText(/have segments/)).toBeNull();
  });

  it("fetches the status again after saving only a kind switch", async () => {
    open("settings/segments");
    await screen.findByText(/1,234 of 1,800/);
    const before = srv.calls.filter((c) => c === "GET /segments/status").length;
    status = { ...status, enabled: false };
    fireEvent.click(screen.getByRole("switch", { name: "Find segments for movies" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByText("Not looking for segments.");
    expect(srv.calls.filter((c) => c === "GET /segments/status").length).toBeGreaterThan(before);
    expect(screen.queryByText(/have segments/)).toBeNull();
  });

  it("shows no audio line when series is off or nothing is to check", async () => {
    srv.settings = { ...srv.settings, segmentSeries: false };
    open("settings/segments");
    await screen.findByText(/1,234 of 1,800/);
    expect(screen.queryByText(/Audio analysis:/)).toBeNull();
  });

  it("shows no audio line when the audio total is 0", async () => {
    status = { ...status, audioTotal: 0, audioChecked: 0 };
    open("settings/segments");
    await screen.findByText(/1,234 of 1,800/);
    expect(screen.queryByText(/Audio analysis:/)).toBeNull();
  });
});
