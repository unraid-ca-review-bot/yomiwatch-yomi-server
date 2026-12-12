import { cleanup, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import type { FileSegments } from "../api/types";
import SegmentsBlock, { segmentKinds } from "./SegmentsBlock";

afterEach(cleanup);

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
    { id: "theintrodb", name: "TheIntroDB", enabled: true, result: "not_found", checkedAt: new Date(Date.now() - 3 * 3600_000).toISOString(), segments: [] },
    { id: "audio", name: "Audio analysis", enabled: true, result: null, checkedAt: null, segments: [] },
  ],
};

describe("SegmentsBlock", () => {
  it("lists the used segments with time range, source and flag", () => {
    render(() => <SegmentsBlock segments={base} />);
    const rows = usedRows();
    expect(rows).toHaveLength(2);
    expect(parts(rows[0])).toEqual(["Intro", "0:42 – 1:52", "Chapters", "Asks"]);
    expect(parts(rows[1])).toEqual(["Credits", "41:10 – end", "Audio analysis", "Skips by itself"]);
  });

  it("shows what each source found", () => {
    render(() => <SegmentsBlock segments={base} />);
    const rows = sourceRows();
    expect(rows[0].textContent).toContain("Chapters");
    expect(rows[0].textContent).toContain("Off");
    expect(rows[1].textContent).toContain("Not found");
    expect(rows[1].textContent).toMatch(/3 h|3 hours|ago/);
    expect(rows[2].textContent).toContain("Not looked up yet");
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
