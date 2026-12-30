import { describe, expect, it } from "vitest";
import { draftPending, emptyDraft, englishPending, losesEnglish, recall, remember } from "./translation";

describe("提示词互译 states", () => {
  it("asks for → until the English is translated, and again after it changes", () => {
    const d = emptyDraft();
    expect(englishPending("a cat", d)).toBe(true);
    expect(draftPending(d)).toBe(false);
    const done = { text: "一只猫", synced: "一只猫", source: "a cat" };
    expect(englishPending("a cat", done)).toBe(false);
    expect(englishPending("a black cat", done)).toBe(true);
    expect(englishPending("a cat", { ...done, text: "" })).toBe(true);
    expect(englishPending("  ", d)).toBe(false);
  });
  it("asks for ← only while the translation differs from what was translated", () => {
    const d = { text: "一只黑猫", synced: "一只猫", source: "a cat" };
    expect(draftPending(d)).toBe(true);
    expect(draftPending({ ...d, text: "一只猫" })).toBe(false);
    expect(draftPending({ ...emptyDraft(), text: "自己写的" })).toBe(true);
    expect(losesEnglish("a cat", d)).toBe(false);
    expect(losesEnglish("a big cat", d)).toBe(true);
    expect(losesEnglish("", emptyDraft())).toBe(false);
  });
  it("keeps the translations of this tab, by language", () => {
    remember("zh", "a cat", "一只猫");
    expect(recall("zh", "a cat")).toEqual({ text: "一只猫", synced: "一只猫", source: "a cat" });
    expect(recall("es", "a cat")).toEqual(emptyDraft());
    for (let i = 0; i < 70; i++) remember("zh", `p${i}`, "x");
    expect(recall("zh", "a cat")).toEqual(emptyDraft());
  });
});
