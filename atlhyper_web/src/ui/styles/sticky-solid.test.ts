/**
 * 钉在上沿或下沿的条（顶栏、连不上的提示、对话页的提问框）底色不透明：半透明时，滚到它后面的字会透出来，和它自己的字叠在一起。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(path.join(__dirname, "app.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
/** 钉在上沿或下沿的条：选择器 → 底色 */
const bars = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
  .filter((m) => /position:sticky/.test(m[2]) && /(?:^|;)(?:top|bottom):\d/.test(m[2]) && !/height:100vh/.test(m[2]))
  .map((m) => ({ selector: m[1].trim(), background: /background(?:-color)?:([^;]+)/.exec(m[2])?.[1] ?? "" }));

describe("钉住的条不透明", () => {
  it("顶栏、连不上的提示、提问框都在检查之列", () => {
    expect(bars.map((b) => b.selector)).toEqual(expect.arrayContaining([".top", ".banner.conn", ".ask.float"]));
  });
  it("底色都写了，且不含透明", () => {
    for (const b of bars) {
      expect(b.background, b.selector).not.toBe("");
      expect(b.background, b.selector).not.toMatch(/transparent|rgba|--(warn|crit|acc)-bg/);
    }
  });
});
