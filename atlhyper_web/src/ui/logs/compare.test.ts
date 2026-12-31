import { describe, expect, it } from "vitest";
import { compareLines } from "./compare";

const HOUR = 3_600_000;
const day = { from: 0, to: 24 * HOUR };
const xs = (line: string) => [...line.matchAll(/[ML]([\d.]+),/g)].map((m) => Number(m[1]));

describe("compareLines", () => {
  it("24 小时里只有几个小时有请求：各画在自己的时刻，中间断开", () => {
    const lines = compareLines([{ t: 6 * HOUR, v: 100 }, { t: 7 * HOUR, v: 200 }, { t: 18 * HOUR, v: 50 }], day, HOUR, 240);
    expect(lines.map(xs)).toEqual([[65, 75], [180, 190]]);
  });
  it("一直有请求：一条线；这段时间之外的不画", () => {
    const hours = Array.from({ length: 26 }, (_, i) => ({ t: (i - 1) * HOUR, v: 10 }));
    const lines = compareLines(hours, day, HOUR, 240);
    expect(lines).toHaveLength(1);
    expect(xs(lines[0])).toHaveLength(24);
  });
  it("每三个小时才有一次请求：各画各的，不当成一格三小时连成一条", () => {
    const lines = compareLines([3, 6, 9].map((h) => ({ t: h * HOUR, v: 10 })), day, HOUR, 240);
    expect(lines.map(xs)).toEqual([[30, 40], [60, 70], [90, 100]]);
  });
  it("柱子半分钟一根、曲线一分钟一格（最近 15 分钟）：一直有请求的照样连着", () => {
    const minutes = Array.from({ length: 15 }, (_, i) => ({ t: i * 60_000, v: 10 }));
    expect(compareLines(minutes, { from: 0, to: 15 * 60_000 }, 30_000, 150)).toHaveLength(1);
  });
  it("只有一格：画柱图一格那么宽；一格都没有：不画", () => {
    expect(compareLines([{ t: 12 * HOUR, v: 9 }], day, HOUR, 240).map(xs)).toEqual([[120, 130]]);
    expect(compareLines([], day, HOUR)).toEqual([]);
  });
});
