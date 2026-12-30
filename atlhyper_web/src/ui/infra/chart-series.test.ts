import { describe, expect, it } from "vitest";
import { chartSeries } from "./chart-series";

const pt = (minute: number, value: number) => ({ timestamp: `2026-12-01T00:0${minute}:00Z`, value });
const of = (series: Parameters<typeof chartSeries>[0], key: string) => chartSeries(series).find((c) => c.key === key)!;

describe("机器的每张图画哪几层", () => {
  it("收与发叠着画，总的那一条另给", () => {
    const c = of({ network: [pt(0, 12), pt(1, 14)], netRx: [pt(0, 10), pt(1, 11)], netTx: [pt(0, 2), pt(1, 3)] }, "network");
    expect(c.layers.map((l) => [l.key, l.points.map((p) => p.v)])).toEqual([["netRx", [10, 11]], ["netTx", [2, 3]]]);
    expect(c.total.map((p) => p.v)).toEqual([12, 14]);
  });
  it("旧版 Station 只给总的：画一层，不画成没有数", () => {
    expect(of({ cpu: [pt(0, 20), pt(1, 30)], cpuUser: [] }, "cpu").layers.map((l) => l.key)).toEqual(["cpu"]);
    expect(of({ diskIO: [pt(0, 5)] }, "diskIO").layers.map((l) => l.key)).toEqual(["diskIO"]);
  });
  it("温度：每格的平均画成面，有每格的最高时另给一条细线", () => {
    const c = of({ temp: [pt(0, 50), pt(1, 52)], tempMax: [pt(0, 71), pt(1, 60)] }, "temp");
    expect([c.total.map((p) => p.v), c.line.map((p) => p.v)]).toEqual([[50, 52], [71, 60]]);
    expect(of({ temp: [pt(0, 50)] }, "temp").line).toEqual([]);
  });
});
