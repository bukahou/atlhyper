import { describe, expect, it } from "vitest";
import { formatBytes } from "@/lib/format";
import { niceMaxBinary, timeChartGeometry } from "./timechart";

const GiB = 1024 ** 3;
const MiB = 1024 ** 2;

describe("二进制单位的轴", () => {
  it("上限往上取到 2 的幂", () => {
    expect(niceMaxBinary(0)).toBe(1);
    expect(niceMaxBinary(GiB)).toBe(GiB);
    expect(niceMaxBinary(1.07e9)).toBe(GiB);
    expect(niceMaxBinary(300 * MiB)).toBe(512 * MiB);
  });
  it("内存图（上限 1 GiB）的刻度是整的：0 B / 512 MiB / 1 GiB，不是 954 MiB / 2 GiB", () => {
    const pts = [
      { t: 0, v: 200 * MiB },
      { t: 60_000, v: 300 * MiB },
    ];
    const g = timeChartGeometry(pts, 400, 160, undefined, GiB, [], undefined, "binary");
    expect(g?.yTicks.map((tk) => formatBytes(tk.v, 0))).toEqual(["0 B", "512 MiB", "1 GiB"]);
    // 阳性对照：不按二进制取时还是十进制的刻度
    const dec = timeChartGeometry(pts, 400, 160, undefined, GiB);
    expect(dec?.yTicks.map((tk) => formatBytes(tk.v, 0))).toEqual(["0 B", "954 MiB", "2 GiB"]);
  });
});
