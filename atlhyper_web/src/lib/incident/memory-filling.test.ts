import { describe, expect, it } from "vitest";
import { memoryFillingChart } from "./memory-filling";

const MIB = 1 << 20;

describe("内存快到上限的曲线", () => {
  const chart = memoryFillingChart(
    {
      pod: "checkout-1", container: "checkout", pods: 1, limitBytes: 512 * MIB, nowBytes: 460 * MIB, perHourBytes: 40 * MIB,
      since: "2026-01-05T09:00:00Z", fullFrom: "2026-01-05T17:00:00Z", fullTo: "2026-01-05T19:00:00Z",
      curve: { from: "2026-01-05T08:00:00Z", stepSeconds: 600, bytes: [100 * MIB, 0, 120 * MIB] },
    },
    { earliest: "最早", latest: "最晚" },
  );

  it("每一格换成它的时刻，没有数的那一格不画成 0", () => {
    expect(chart.points).toEqual([
      { t: Date.parse("2026-01-05T08:00:00Z"), v: 100 * MIB },
      { t: Date.parse("2026-01-05T08:20:00Z"), v: 120 * MIB },
    ]);
  });

  it("横轴画到最晚到上限的时刻，估的两头各一条竖线", () => {
    expect(chart.span).toEqual({ from: Date.parse("2026-01-05T08:00:00Z"), to: Date.parse("2026-01-05T19:00:00Z") });
    expect(chart.marks.map((m) => [m.label, new Date(m.t).toISOString()])).toEqual([["最早", "2026-01-05T17:00:00.000Z"], ["最晚", "2026-01-05T19:00:00.000Z"]]);
  });
});
