import { describe, expect, it } from "vitest";
import { tempLines } from "./temp-lines";

const pt = (timestamp: string, value: number) => ({ timestamp, value });

describe("节点温度曲线", () => {
  it("每格的平均画成线；有每格最高值时另给一条（与平均对齐到同一组时刻）", () => {
    const r = tempLines({ temp: [pt("2026-12-01T00:00:00Z", 50), pt("2026-12-01T00:05:00Z", 52)], tempMax: [pt("2026-12-01T00:00:00Z", 71), pt("2026-12-01T00:05:00Z", 60)] });
    expect(r.avg.map((p) => p.v)).toEqual([50, 52]);
    expect(r.peak?.map((p) => p.v)).toEqual([71, 60]);
    expect(r.peak?.[0].t).toBe(r.avg[0].t);
  });
  it("一格只有一个读数（1 小时以内）时没有最高值那条", () => {
    expect(tempLines({ temp: [pt("2026-12-01T00:00:00Z", 50)] }).peak).toBeNull();
    expect(tempLines({ temp: [pt("2026-12-01T00:00:00Z", 50)], tempMax: [] }).peak).toBeNull();
  });
});
