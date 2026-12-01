import { describe, expect, it } from "vitest";
import { scatterGeometry } from "./scatter";

describe("scatterGeometry", () => {
  it("没有点不画", () => {
    expect(scatterGeometry([], 100, 50)).toBeNull();
  });
  it("最早的在最左、最晚的在最右；越慢越靠上", () => {
    const g = scatterGeometry([{ t: 0, v: 100 }, { t: 1000, v: 900 }], 100, 50)!;
    expect(g.max).toBe(1000);
    expect(g.xy[0].x).toBe(0);
    expect(g.xy[1].x).toBe(100);
    expect(g.xy[1].y).toBeLessThan(g.xy[0].y);
  });
  it("只有一个点时放在中间", () => {
    expect(scatterGeometry([{ t: 5, v: 1 }], 100, 50)!.xy[0].x).toBe(50);
  });
});
