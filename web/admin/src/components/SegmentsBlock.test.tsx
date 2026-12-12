import { cleanup, render } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileSegments } from "../api/types";
import SegmentsBlock, { segmentKinds } from "./SegmentsBlock";

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-12T12:00:00Z"));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const parts = (li: Element) => [...li.querySelectorAll(":scope > .meta > .meta-item")].map((p) => p.textContent?.replace(/,\s*$/, "").trim());
const usedRows = () => [...document.querySelectorAll(".segments-used > li")];
const sourceRows = () => [...document.querySelectorAll(".segments-source")];

const base: FileSegments = {
  used: [
    { kind: "intro", startS: 42, endS: 112, auto: false, source: "chapters" },
    { kind: "credits", startS: 2470, endS: null, auto: true, source: "audio" },
  ],
  sources: [
    { id: "chapters", name: "Chapters", enabled: false, result: null, checkedAt: null, segments: [] },
    { id: "theintrodb", name: "TheIntroDB", enabled: true, result: "not_found", checkedAt: "2026-12-12T09:00:00Z", segments: [] },
    { id: "audio", name: "Audio analysis", enabled: true, result: null, checkedAt: null, segments: [] },
  ],
};

describe("SegmentsBlock", () => {
  it("lists the used segments with time range, source and flag", () => {
    render(() => <SegmentsBlock segments={base} />);
    const rows = usedRows();
    expect(rows).toHaveLength(2);
    expect(parts(rows[0])).toEqual(["Intro", "0:42 – 1:52", "Chapters in the file", "Asks"]);
    expect(parts(rows[1])).toEqual(["Credits", "41:10 – end", "Audio analysis", "Skips by itself"]);
  });

  it("shows what each source found", () => {
    render(() => <SegmentsBlock segments={base} />);
    const rows = sourceRows();
    expect(rows[0].textContent).toContain("Chapters in the file");
    expect(rows[0].textContent).toContain("Off");
    expect(rows[1].textContent).toContain("Not found");
    expect(rows[1].textContent).toContain("3 hours ago");
    expect(rows[2].textContent).toContain("Not looked up yet");
  });

  it("says a gone source does not know the title", () => {
    const s: FileSegments = {
      used: [],
      sources: [{ id: "theintrodb", name: "TheIntroDB", enabled: true, result: "gone", checkedAt: "2026-12-12T11:00:00Z", segments: [] }],
    };
    render(() => <SegmentsBlock segments={s} />);
    expect(sourceRows()[0].textContent).toContain("Unknown to this source");
  });

  it("flags unsure, unused and non-fitting rows", () => {
    const s: FileSegments = {
      used: [],
      sources: [
        {
          id: "a", name: "A", enabled: true, result: "found", checkedAt: new Date().toISOString(),
          segments: [
            { kind: "intro", startS: 1, endS: 2, certain: false, used: false, fits: true },
            { kind: "recap", startS: 3, endS: 4, certain: true, used: false, fits: false },
          ],
        },
      ],
    };
    render(() => <SegmentsBlock segments={s} />);
    const t = document.querySelector(".segments-sources")!.textContent!;
    expect(t).toContain("unsure");
    expect(t).toContain("not used");
    expect(t).toContain("does not fit");
    // The row that does not fit is not "not used" as well.
    const rows = [...document.querySelectorAll(".segments-source-row")].map((r) => r.textContent!);
    expect(rows[0]).toContain("not used");
    expect(rows[1]).toContain("does not fit");
    expect(rows[1]).not.toContain("not used");
  });

  it("says No segments when none is used", () => {
    render(() => <SegmentsBlock segments={{ used: [], sources: [] }} />);
    expect(document.body.textContent).toContain("No segments");
    expect(usedRows()).toHaveLength(0);
  });

  it("formats an hour or more as h:mm:ss", () => {
    render(() => <SegmentsBlock segments={{ used: [{ kind: "credits", startS: 3725, endS: null, auto: true, source: "x" }], sources: [] }} />);
    expect(parts(usedRows()[0])[1]).toBe("1:02:05 – end");
  });

  it("segmentKinds gives distinct kinds in start order", () => {
    expect(segmentKinds(undefined)).toEqual([]);
    expect(segmentKinds({ used: [
      { kind: "credits", startS: 2000, endS: null, auto: true, source: "a" },
      { kind: "intro", startS: 10, endS: 20, auto: true, source: "a" },
      { kind: "intro", startS: 30, endS: 40, auto: true, source: "a" },
    ], sources: [] })).toEqual(["intro", "credits"]);
  });
});
