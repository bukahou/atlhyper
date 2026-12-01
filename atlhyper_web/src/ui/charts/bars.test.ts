import { describe, expect, it } from "vitest";
import { barsGeometry } from "./bars";

describe("barsGeometry", () => {
  it("没有点不画", () => {
    expect(barsGeometry([], ["a"], 100, 50)).toBeNull();
  });
  it("每点一根柱，按层从下往上叠；为 0 的层不画；上限取好看的数", () => {
    const g = barsGeometry([{ e: 2, i: 8 }, { e: 0, i: 4 }], ["e", "i"], 100, 50)!;
    expect(g.max).toBe(10);
    expect(g.bars).toHaveLength(2);
    const [first, second] = g.bars;
    expect(first.segs.map((s) => s.key)).toEqual(["e", "i"]);
    expect(first.segs[0].y).toBeGreaterThan(first.segs[1].y); // 先叠的在下面
    expect(first.segs[0].h + first.segs[1].h).toBeCloseTo(50);
    expect(second.segs.map((s) => s.key)).toEqual(["i"]);
    expect(second.x).toBeGreaterThan(first.x);
    expect(first.total).toBe(10);
  });
});
