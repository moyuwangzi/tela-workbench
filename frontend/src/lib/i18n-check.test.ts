// The dictionary check (npm run i18n:check) finds what it should.
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
// @ts-expect-error: a plain .mjs build script, no types
import { check, goSample, matcher, recipeKeys, serverMessages } from "../../scripts/i18n-check.mjs";

describe("i18n check", () => {
  it("missing translations and stray placeholders", () => {
    const keys = new Map([["已选 {n} 个", "a.vue:1"], ["保存", "b.ts:2"]]);
    const problems: string[] = check(keys, { en: { "已选 {n} 个": "{count} selected", "保存": "Save" }, es: { "保存": "Guardar" } });
    expect(problems).toEqual([
      'en: {count} in the translation of "已选 {n} 个" is not in the key',
      'es: no translation for "已选 {n} 个" (a.vue:1)',
    ]);
  });

  it("server messages: whole messages of the Go code, joined literals, no prompts / field checks / pieces", () => {
    const dir = mkdtempSync(join(tmpdir(), "i18n-"));
    mkdirSync(join(dir, "internal", "prompts"), { recursive: true });
    mkdirSync(join(dir, "internal", "web"));
    writeFileSync(join(dir, "internal", "prompts", "p.go"), 'const P = "写给 AI 的话"\n');
    writeFileSync(join(dir, "internal", "web", "w.go"), [
      'return apperr.User("找不到文件：%s", name)',
      'msg := fmt.Sprintf("内存快用完了（%s GB）。" +',
      '\t"再试一次", x)',
      'invalid("seconds 要在 1 到 22 之间")',
      'name := "正在换上「" + slot + "」用的模型"',
      'zip := fmt.Sprintf("作品_%d个.zip", n)',
      'log("plain ascii")',
    ].join("\n"));
    writeFileSync(join(dir, "internal", "web", "w_test.go"), 'want := "测试里的字"\n');
    const found: Map<string, string> = serverMessages(join(dir, "internal"));
    expect([...found.keys()]).toEqual(["找不到文件：%s", "内存快用完了（%s GB）。再试一次"]);
    expect(found.get("找不到文件：%s")).toMatch(/w\.go:1$/);
  });

  it("goSample and matcher find messages the way the browser's tr() does", () => {
    expect(goSample("写出 %d 帧，%.1f%% 完成，%q")).toBe("写出 X 帧，X% 完成，X");
    const known = matcher({ "找不到文件：{0}": "File not found: {0}", "已取消": "Cancelled" });
    expect(known(goSample("找不到文件：%s"))).toBe(true);
    expect(known("已取消")).toBe(true);
    expect(known(goSample("找不到 %s"))).toBe(false);
  });

  it("recipe texts are collected from recipes.json", () => {
    const dir = mkdtempSync(join(tmpdir(), "i18n-"));
    writeFileSync(join(dir, "r.json"), JSON.stringify({ recipes: [{ id: "x", name: "出图", slots: [{ label: "参考图", key: "ref" }] }] }));
    expect([...recipeKeys(join(dir, "r.json")).keys()]).toEqual(["出图", "参考图"]);
  });
});
