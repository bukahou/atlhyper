import { describe, expect, it } from "vitest";
import { CHART_PAD, nearestIndex, niceMax, timeChartGeometry } from "./timechart";

describe("niceMax", () => {
  it("往上取到好看的数", () => {
    expect(niceMax(0)).toBe(1);
    expect(niceMax(7)).toBe(10);
    expect(niceMax(18)).toBe(20);
    expect(niceMax(42e6)).toBe(50e6);
    expect(niceMax(100)).toBe(100);
  });
});

describe("timeChartGeometry", () => {
  const pts = [
    { t: 0, v: 0 },
    { t: 60_000, v: 50 },
    { t: 120_000, v: 100 },
  ];
  it("少于两个点或画布太窄时不画", () => {
    expect(timeChartGeometry(pts.slice(0, 1), 400, 170)).toBeNull();
    expect(timeChartGeometry(pts, 40, 170)).toBeNull();
  });
  it("横轴铺满绘图区，纵轴从 0 到上限", () => {
    const g = timeChartGeometry(pts, 400, 170, 100)!;
    expect(g.coords[0].x).toBe(CHART_PAD.left);
    expect(g.coords[2].x).toBe(400 - CHART_PAD.right);
    expect(g.coords[0].y).toBe(170 - CHART_PAD.bottom);
    expect(g.coords[2].y).toBe(CHART_PAD.top);
    expect(g.yTicks.map((t) => t.v)).toEqual([0, 50, 100]);
    expect(g.xTicks).toHaveLength(4);
  });
  it("超出上限的值压在顶上", () => {
    const g = timeChartGeometry([{ t: 0, v: 150 }, { t: 1, v: 0 }], 400, 170, 100)!;
    expect(g.coords[0].y).toBe(CHART_PAD.top);
  });
  it("悬停找最近的点", () => {
    const g = timeChartGeometry(pts, 400, 170, 100)!;
    expect(nearestIndex(g.coords, g.coords[1].x + 3)).toBe(1);
    expect(nearestIndex(g.coords, 0)).toBe(0);
  });
  it("参考线（如上限）：纵轴要放得下它，没给时不画", () => {
    expect(timeChartGeometry(pts, 400, 170)!.refY).toBeNull();
    const g = timeChartGeometry(pts, 400, 170, undefined, 150)!;
    expect(g.yTicks[2].v).toBe(200);
    expect(g.refY).toBeCloseTo(170 - CHART_PAD.bottom - (150 / 200) * (170 - CHART_PAD.bottom - CHART_PAD.top));
    // 给了纵轴上限、参考线又在上限之外：不画
    expect(timeChartGeometry(pts, 400, 170, 100, 150)!.refY).toBeNull();
  });
});

describe("timeChartGeometry 的附加线", () => {
  it("附加线按同一纵轴画，纵轴上限也算上附加线", () => {
    const main = [{ t: 0, v: 100 }, { t: 60_000, v: 120 }];
    const p99 = [{ t: 0, v: 300 }, { t: 60_000, v: 380 }];
    const g = timeChartGeometry(main, 400, 170, undefined, undefined, [p99])!;
    expect(g.yTicks[2].v).toBe(500);
    expect(g.extraLines).toHaveLength(1);
    expect(g.extraLines[0].startsWith("M")).toBe(true);
  });

  it("不足两个点的附加线不画", () => {
    const main = [{ t: 0, v: 1 }, { t: 1, v: 2 }];
    const g = timeChartGeometry(main, 400, 170, undefined, undefined, [[{ t: 0, v: 3 }]])!;
    expect(g.extraLines).toEqual([""]);
  });
});
