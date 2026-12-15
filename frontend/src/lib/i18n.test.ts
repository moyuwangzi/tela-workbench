import { afterEach, describe, expect, it } from "vitest";
import { t, tr, trDeep, useDictionary } from "./i18n";

afterEach(() => useDictionary({}, "zh"));

describe("t", () => {
  it("Chinese is the source: no dictionary needed", () => {
    expect(t("已选 {n} 个镜头", { n: 3 })).toBe("已选 3 个镜头");
  });
  it("translates and fills placeholders", () => {
    useDictionary({ "已选 {n} 个镜头": "{n} {n|shot|shots} selected" }, "en");
    expect(t("已选 {n} 个镜头", { n: 1 })).toBe("1 shot selected");
    expect(t("已选 {n} 个镜头", { n: 4 })).toBe("4 shots selected");
  });
  it("falls back to the Chinese key, and leaves unknown placeholders", () => {
    useDictionary({ x: "" }, "en");
    expect(t("没有的句子 {a}", { b: 1 })).toBe("没有的句子 {a}");
    expect(t("x")).toBe("x");
  });
});

describe("tr (server messages)", () => {
  it("leaves Chinese alone in Chinese", () => {
    useDictionary({ "引擎没开": "Engine is off" }, "zh");
    expect(tr("引擎没开")).toBe("引擎没开");
  });
  it("exact entries and {0} patterns; the most specific pattern wins", () => {
    useDictionary({
      "引擎没开": "Engine is off",
      "找不到文件：{0}": "File not found: {0}",
      "找不到文件：{0}（{1}）": "File not found: {0} ({1})",
      "演员": "actor",
    }, "en");
    expect(tr("引擎没开")).toBe("Engine is off");
    expect(tr("找不到文件：a.png")).toBe("File not found: a.png");
    expect(tr("找不到文件：a.png（演员）")).toBe("File not found: a.png (actor)");
    expect(tr("no Chinese here")).toBe("no Chinese here");
    expect(tr(null)).toBe(null);
  });
  it("trDeep translates strings inside objects and arrays", () => {
    useDictionary({ "草稿": "Draft" }, "en");
    expect(trDeep({ a: ["草稿", 2], b: { c: "草稿" } })).toEqual({ a: ["Draft", 2], b: { c: "Draft" } });
  });
});
