import { describe, expect, it } from "vitest";
import { CHART_PAD, drawableBand, nearestIndex, niceMax, timeChartGeometry } from "./timechart";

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

describe("timeChartGeometry 的平时范围带", () => {
  const pts = [
    { t: 0, v: 100 },
    { t: 60_000, v: 120 },
  ];
  it("带的上下沿按同一纵轴换算，纵轴要放得下带的上沿", () => {
    const g = timeChartGeometry(pts, 400, 170, undefined, undefined, [], { low: 140, high: 260 })!;
    expect(g.yTicks[2].v).toBe(500);
    const y = (v: number) => 170 - CHART_PAD.bottom - (v / 500) * (170 - CHART_PAD.bottom - CHART_PAD.top);
    expect(g.band).not.toBeNull();
    expect(g.band!.top).toBeCloseTo(y(260));
    expect(g.band!.bottom).toBeCloseTo(y(140));
  });
  it("没给带时为 null", () => {
    expect(timeChartGeometry(pts, 400, 170)!.band).toBeNull();
  });
});

describe("drawableBand", () => {
  it("还在学或没有基线时不画带", () => {
    expect(drawableBand(null)).toBeUndefined();
    expect(drawableBand({ low: 1, high: 2, learning: true })).toBeUndefined();
    expect(drawableBand({ low: 1, high: 2, learning: false })).toEqual({ low: 1, high: 2 });
  });
});

describe("横轴照所看的那一段时间画", () => {
  const at = Date.parse("2026-01-05T03:00:00Z");
  const few = [{ t: at - 10_000, v: 1 }, { t: at, v: 2 }];

  it("只有几秒的数据：四个刻度铺满一小时，曲线画在右边那一小段，左边空着", () => {
    const g = timeChartGeometry(few, 640, 200, undefined, undefined, [], undefined, "decimal", { from: at - 3600_000, to: at })!;
    expect(g.xTicks.map((x) => x.t)).toEqual([at - 3600_000, at - 2400_000, at - 1200_000, at]);
    expect(g.coords[0].x).toBeGreaterThan(g.plot.right - 5);
  });

  it("点超出所看的那一段：照点的来；不给时和以前一样", () => {
    const g = timeChartGeometry(few, 640, 200, undefined, undefined, [], undefined, "decimal", { from: at - 5_000, to: at - 1_000 })!;
    expect([g.xTicks[0].t, g.xTicks[3].t]).toEqual([at - 10_000, at]);
    expect(timeChartGeometry(few, 640, 200)!.xTicks[0].t).toBe(at - 10_000);
  });
});

describe("隔了太久的两点不连", () => {
  const DAY = 86400_000;
  const pts = [0, 1, 2, 10, 11].map((d) => ({ t: d * DAY, v: 50 }));
  it("给了最多隔多久：断成两段，面积也各是各的；不给时照旧连着", () => {
    const g = timeChartGeometry(pts, 400, 170, 100, undefined, [], undefined, "decimal", undefined, 1.5 * DAY)!;
    expect(g.line.match(/M/g)).toHaveLength(2);
    expect(g.area.match(/Z/g)).toHaveLength(2);
    const whole = timeChartGeometry(pts, 400, 170, 100)!;
    expect(whole.line.match(/M/g)).toHaveLength(1);
    expect(whole.area.match(/Z/g)).toHaveLength(1);
  });
  it("单独一点（前后都隔着）也画得出来", () => {
    const g = timeChartGeometry([...pts, { t: 20 * DAY, v: 80 }], 400, 170, 100, undefined, [], undefined, "decimal", undefined, 1.5 * DAY)!;
    expect(g.line.split("M").filter(Boolean).map((run) => run.split("L").length)).toEqual([3, 2, 2]);
  });
});
