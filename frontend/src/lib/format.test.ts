// The numbers the page shows must match the server: frame counts, pixel sizes (the same fixture the Go
// parity tests use, made from the old Python code), and how durations and sizes read.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { beforeEach, describe, expect, it } from "vitest";
import { bytes, framesFor, moveItem, sizeFor, sizeShort, srcUrl, timecode } from "./format";
import { useDictionary } from "./i18n";
import { targetSize } from "./upscale";

const fixture = JSON.parse(readFileSync(resolve(__dirname, "../../../testdata/parity/media.json"), "utf8")) as {
  frames: { s: number; for: number }[];
  size: { aw: number; ah: number; mp: number; cap: number; w: number; h: number }[];
  upscale_target: { w: number; h: number; s: number; tw: number; th: number }[];
};

beforeEach(() => useDictionary({}, "zh"));

describe("same as the server", () => {
  it("framesFor", () => {
    expect(fixture.frames.length).toBeGreaterThan(10);
    for (const c of fixture.frames) expect([c.s, framesFor(c.s)]).toEqual([c.s, c.for]);
  });
  it("sizeFor", () => {
    expect(fixture.size.length).toBeGreaterThan(500);
    for (const c of fixture.size) expect([c, sizeFor(c.aw, c.ah, c.mp, c.cap || null)]).toEqual([c, [c.w, c.h]]);
  });
  it("targetSize", () => {
    for (const c of fixture.upscale_target) expect([c, targetSize(c.w, c.h, c.s)]).toEqual([c, [c.tw, c.th]]);
  });
});

describe("reading", () => {
  it("timecode", () => {
    expect(timecode(4.24)).toBe("4.2 秒");
    expect(timecode(null)).toBe("0 秒");
    expect(timecode(65.4)).toBe("1:05");
    expect(timecode(59.96)).toBe("1:00");
  });
  it("timecode in English", () => {
    useDictionary({ "{s} 秒": "{s} s" }, "en");
    expect(timecode(4.25)).toBe("4.3 s");
  });
  it("bytes", () => {
    expect(bytes(10)).toBe("1 KB");
    expect(bytes(0)).toBe("0 KB");
    expect(bytes(5 * 2 ** 20)).toBe("5.0 MB");
    expect(bytes(3 * 2 ** 30)).toBe("3.0 GB");
  });
  it("srcUrl", () => {
    expect(srcUrl("u:a.png")).toBe("files/uploads/a.png");
    expect(srcUrl("o:b.mp4")).toBe("files/outputs/b.mp4");
  });
  it("moveItem", () => {
    const a = [1, 2, 3];
    expect(moveItem(a, 0, 2)).toBe(true);
    expect(a).toEqual([2, 3, 1]);
    expect(moveItem(a, 1, 1)).toBe(false);
    expect(moveItem(a, 0, 3)).toBe(false);
  });
});

describe("sizeShort (MiniMax-H3's 768p and 2K)", () => {
  it("fixes the short side and rounds the long side down to 32", () => {
    expect(sizeShort(16, 9, 768)).toEqual([1344, 768]);
    expect(sizeShort(9, 16, 768)).toEqual([768, 1344]);
    expect(sizeShort(21, 9, 768)).toEqual([1792, 768]);
    expect(sizeShort(16, 9, 1440)).toEqual([2560, 1440]);
    expect(sizeShort(3, 4, 1440)).toEqual([1440, 1920]);
  });
});
