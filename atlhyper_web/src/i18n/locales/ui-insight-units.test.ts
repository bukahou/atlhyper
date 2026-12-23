import { describe, expect, it } from "vitest";
import { insightEn } from "./ui-insight-en";
import { insightJa } from "./ui-insight-ja";
import { insightZh } from "./ui-insight-zh";

// 结论句里 …Ms / …Seconds / …Bytes / rps 这几类参数在显示时已带单位（usePhraseText），模板里不能再写一遍
const unitAfter: [RegExp, RegExp][] = [
  [/\{\w*Ms\}/g, /^\s*(毫秒|ミリ秒|ms\b|秒|s\b)/],
  [/\{\w*Seconds\}/g, /^\s*(秒|分|時間|小时|s\b)/],
  [/\{\w*Bytes\}/g, /^\s*(字节|バイト|B\b|KB\b|MB\b|GB\b|KiB\b|MiB\b|GiB\b)/],
  [/\{rps\}/g, /^\s*(\/秒|\/s\b|每秒)/],
];

function doubledUnits(codes: Record<string, string>): string[] {
  const found: string[] = [];
  for (const [code, text] of Object.entries(codes)) {
    for (const [placeholder, unit] of unitAfter) {
      for (const m of text.matchAll(placeholder)) {
        if (unit.test(text.slice((m.index ?? 0) + m[0].length))) found.push(`${code}: ${m[0]}`);
      }
    }
  }
  return found;
}

describe("结论句模板不重复写单位", () => {
  it("中文", () => {
    expect(doubledUnits(insightZh.codes)).toEqual([]);
  });
  it("日文", () => {
    expect(doubledUnits(insightJa.codes)).toEqual([]);
  });
  it("英文", () => {
    expect(doubledUnits(insightEn.codes)).toEqual([]);
  });
});
