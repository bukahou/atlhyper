/**
 * 卡片标题与内容左边对齐：带留白的卡片（.card.pad）自己已经有 16px，里面的标题栏不再另加左右留白。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(path.join(__dirname, "app.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
/** padding 简写 → [上, 右, 下, 左] 的像素数 */
function padding(selector: string): number[] {
  const rules = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => m[1].split(",").some((s) => s.trim() === selector));
  const value = rules.map((m) => /(?:^|;)padding:([^;]+)/.exec(m[2])?.[1]).filter(Boolean).at(-1);
  if (!value) return [];
  const p = value.trim().split(/\s+/).map((v) => parseFloat(v));
  return [p[0], p[1] ?? p[0], p[2] ?? p[0], p[3] ?? p[1] ?? p[0]];
}

describe("卡片标题与内容左边对齐", () => {
  it("普通卡片：标题栏与正文留白一样宽", () => {
    expect(padding(".card-hd")[3]).toBe(padding(".card-bd")[3]);
    expect(padding(".card-hd")[1]).toBe(padding(".card-bd")[1]);
  });
  it("带留白的卡片：标题栏左右不再加", () => {
    expect(padding(".card.pad")[3]).toBe(padding(".card-hd")[3]);
    const inPad = padding(".card.pad > .card-hd");
    expect([inPad[1], inPad[3]]).toEqual([0, 0]);
  });
});
