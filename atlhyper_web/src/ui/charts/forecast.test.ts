import { describe, expect, it } from "vitest";
import { FORECAST_LABEL_GAP, forecastGeometry, nearestForecastPoint, tickText } from "./forecast";

const hist = [
  { day: "2026-11-29", value: 70 },
  { day: "2026-11-30", value: 74 },
  { day: "2026-12-01", value: 78 },
];
const proj = [
  { day: "2026-12-02", value: 90, low: 85, high: 95 },
  { day: "2026-12-03", value: 100, low: 92, high: 100 },
];

describe("forecastGeometry", () => {
  it("实际的线从第一天到今天，往后推的虚线从今天接着画，满线与告警线换成坐标", () => {
    const g = forecastGeometry(hist, proj, 85, 600, 230)!;
    expect(g.points).toHaveLength(5);
    expect(g.points.filter((p) => p.past)).toHaveLength(3);
    expect(g.now.x).toBeCloseTo(g.points[2].x);
    expect(g.projLine.startsWith(`M${g.now.x.toFixed(1)},`)).toBe(true);
    expect(g.cone.endsWith("Z")).toBe(true);
    expect(g.fullX).toBeCloseTo(g.points[4].x);
    expect(g.alertY).toBeGreaterThan(g.fullY); // 告警线在满线下面
    expect(g.xTicks[0].day).toBe("2026-11-29");
    expect(g.xTicks[g.xTicks.length - 1].day).toBe("2026-12-03");
  });
  it("没有往后推（数据不够、不会满）时只画实际的线", () => {
    const g = forecastGeometry(hist, [], null, 600, 230)!;
    expect(g.projLine).toBe("");
    expect(g.cone).toBe("");
    expect(g.fullX).toBeNull();
    expect(g.alertY).toBeNull();
  });
  it("满线不是 100 时（节点系统盘按 90%）：满线、到满的那一天都按它", () => {
    const disk = [
      { day: "2026-12-02", value: 85, low: 82, high: 88 },
      { day: "2026-12-03", value: 90, low: 86, high: 90 },
    ];
    const g = forecastGeometry(hist, disk, 85, 600, 230, 90)!;
    const g100 = forecastGeometry(hist, disk, 85, 600, 230)!;
    expect(g.fullY).toBeGreaterThan(g100.fullY); // 90 的线在 100 的线下面
    expect(g.fullX).toBeCloseTo(g.points[4].x);
    expect(g100.fullX).toBeNull();
    expect(g.alertY).toBeGreaterThan(g.fullY);
    expect(forecastGeometry(hist, disk, 95, 600, 230, 90)!.alertY).toBeNull(); // 告警线在满线以上时不画
  });
  it("满线与告警线靠得近时（满 90%、警告 85%）两行字错开：满线的字在线上方，告警线的字挪到线下方，不叠在一起", () => {
    const g = forecastGeometry(hist, proj, 85, 600, 230, 90)!;
    expect(g.alertY! - g.fullY).toBeLessThan(FORECAST_LABEL_GAP); // 两条线本身靠得近
    expect(g.fullLabelY).toBeCloseTo(g.fullY - 5);
    expect(g.alertLabelY!).toBeGreaterThan(g.alertY!); // 挪到线下方
    expect(g.alertLabelY! - g.fullLabelY).toBeGreaterThanOrEqual(FORECAST_LABEL_GAP);
  });
  it("对照：两条线离得开时（满 100%、警告 80%）字都在各自的线上方，与原来一样", () => {
    const g = forecastGeometry(hist, proj, 80, 600, 230)!;
    expect(g.fullLabelY).toBeCloseTo(g.fullY - 5);
    expect(g.alertLabelY).toBeCloseTo(g.alertY! - 5);
    expect(forecastGeometry(hist, [], null, 600, 230)!.alertLabelY).toBeNull();
  });
  it("点太少或太窄画不了", () => {
    expect(forecastGeometry([hist[0]], [], 85, 600, 230)).toBeNull();
    expect(forecastGeometry([], proj, 85, 600, 230)).toBeNull();
    expect(forecastGeometry(hist, proj, 85, 40, 230)).toBeNull();
  });
  it("悬停找最近的点", () => {
    const g = forecastGeometry(hist, proj, 85, 600, 230)!;
    expect(nearestForecastPoint(g.points, g.points[3].x + 1)).toBe(3);
  });
});

describe("更早的：接在预测用的那一段左边", () => {
  const earlier = [
    { day: "2026-11-24", value: 50 },
    { day: "2026-11-25", value: 52 },
    { day: "2026-11-28", value: 60 },
  ];
  const g = forecastGeometry(hist, proj, 85, 600, 230, 100, earlier)!;
  it("横轴从更早的第一天画起；预测用的那一段从哪里开始记着，它的线不连到更早的上面", () => {
    expect(g.xTicks[0].day).toBe("2026-11-24");
    expect(g.points.map((p) => p.day).slice(0, 4)).toEqual(["2026-11-24", "2026-11-25", "2026-11-28", "2026-11-29"]);
    expect(g.points.map((p) => p.earlier ?? false)).toEqual([true, true, true, false, false, false, false, false]);
    expect(g.usedFrom).toBeCloseTo(g.points[3].x);
    expect(g.histLine.startsWith(`M${g.points[3].x.toFixed(1)},`)).toBe(true);
  });
  it("中间没有数的几天断开；前一天紧挨着的接到预测用的第一天", () => {
    const runs = g.earlierLine.split("M").filter(Boolean).map((r) => r.split("L"));
    expect(runs.map((r) => r.length)).toEqual([2, 2]);
    expect(Number(runs[1][1].split(",")[0])).toBeCloseTo(g.points[3].x, 1);
    const apart = forecastGeometry(hist, proj, 85, 600, 230, 100, earlier.slice(0, 2))!;
    expect(apart.earlierLine.split("M").filter(Boolean).map((r) => r.split("L").length)).toEqual([2]);
  });
  it("没有更早的：与原来一样，没有分界", () => {
    const plain = forecastGeometry(hist, proj, 85, 600, 230)!;
    expect([plain.earlierLine, plain.usedFrom]).toEqual(["", null]);
    expect(forecastGeometry(hist, proj, 85, 600, 230, 100, [])).toEqual(plain);
  });
});

describe("tickText：横轴上的日期", () => {
  it("与今天同一年的写月日，不同年的带上年", () => {
    expect([tickText("2026-12-03", "2026-12-31"), tickText("2025-12-03", "2026-12-31"), tickText("2027-01-20", "2026-12-31")]).toEqual(["12-03", "2025-12-03", "2027-01-20"]);
  });
});
