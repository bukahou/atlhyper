/**
 * 表格里「条 + 数字」的一格（.sp）：格子窄了先缩左边的条，数字一个字都不能少（少了「%」就不知道是什么数）。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(path.join(__dirname, "app.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
/** 某个选择器（可与别的并列）的全部声明，后写的覆盖先写的 */
function declarations(selector: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (!m[1].split(",").some((s) => s.trim() === selector)) continue;
    for (const d of m[2].split(";")) {
      const i = d.indexOf(":");
      if (i > 0) out[d.slice(0, i).trim()] = d.slice(i + 1).trim();
    }
  }
  return out;
}

describe("条 + 数字的一格", () => {
  it("数字不缩，也不要求比格子的六成更宽", () => {
    const em = declarations(".sp em");
    expect(em["white-space"]).toBe("nowrap");
    expect(em["flex"]).toBe("none");
    expect(em["min-width"]).toBe("min(56px,60%)");
  });
  it("条（曲线、量条）都能缩到很窄", () => {
    for (const bar of [".sp > svg", ".sp > .meter"]) {
      expect(declarations(bar)["flex"]).toBe("1 1 0");
      expect(parseInt(declarations(bar)["min-width"], 10)).toBeLessThanOrEqual(16);
    }
  });
});
