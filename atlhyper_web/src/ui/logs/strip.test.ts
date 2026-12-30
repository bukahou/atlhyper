import { describe, expect, it } from "vitest";
import { pickedSpan, stripBars } from "./strip";

const at = (error: number, info: number) => ({ error, warn: 0, info, other: 0 });

describe("细柱图", () => {
  it("有错的格子一定看得见红，没有错的不标；没有日志的格子是空的", () => {
    const bars = stripBars([at(1, 9999), at(0, 5000), at(0, 0), at(3, 0)]);
    expect(bars[0]).toMatchObject({ total: 10000, height: 100, errorShare: 25 });
    expect(bars[1]).toMatchObject({ height: 50, errorShare: 0 });
    expect(bars[2]).toMatchObject({ height: 0, errorShare: 0 });
    expect(bars[3]).toMatchObject({ height: 8, errorShare: 100 });
  });
  it("拖过的几格换成起止：从右往左拖也行，到最后一格时到时间窗末尾；只点一下不算", () => {
    const times = ["2026-02-01T10:00:00Z", "2026-02-01T10:01:00Z", "2026-02-01T10:02:00Z"];
    expect(pickedSpan(times, [1, 0], undefined, 60_000)).toEqual({ from: times[0], to: times[2] });
    expect(pickedSpan(times, [1, 2], "2026-02-01T10:02:30Z", 60_000)).toEqual({ from: times[1], to: "2026-02-01T10:02:30Z" });
    expect(pickedSpan(times, [1, 2], undefined, 60_000)).toEqual({ from: times[1], to: "2026-02-01T10:03:00.000Z" });
    expect(pickedSpan(times, [1, 1], undefined, 60_000)).toBeNull();
  });
});
