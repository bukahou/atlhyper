import { describe, expect, it } from "vitest";
import { chainGeometry } from "./chain";

describe("chainGeometry", () => {
  it("每环一条带，缺点处把线断开；起点按时间连成虚线", () => {
    const g = chainGeometry(
      [
        { values: [1, 2, null, 4, 5], onsetIndex: 3, marks: [] },
        { values: [10, 10, 10, 10, 10], yMax: 100, onsetIndex: 1, marks: [2, 9] },
        { values: [null, null, null, null, null], onsetIndex: null, marks: [] },
      ],
      5,
      416,
      64,
    )!;
    expect(g.plotHeight).toBe(192);
    expect(g.lanes[0].line.match(/M/g)).toHaveLength(2);
    expect(g.lanes[1].line.match(/M/g)).toHaveLength(1);
    expect(g.lanes[2].line).toBe("");
    expect(g.lanes[1].top).toBe(64);
    // 第二环的起点更早，虚线从它连到第一环
    expect(g.propagation.startsWith(`M${g.x(1).toFixed(1)}`)).toBe(true);
    // 越界的标记丢掉
    expect(g.lanes[1].marks).toEqual([g.x(2)]);
    expect(g.lanes[2].onset).toBeNull();
  });

  it("起点那一刻没有数据时落在带的中线", () => {
    const g = chainGeometry([{ values: [null, 1, 2], onsetIndex: 0, marks: [] }], 3, 200, 60)!;
    expect(g.lanes[0].onset).toEqual({ x: g.x(0), y: 30 });
    expect(g.propagation).toBe("");
  });

  it("指针位置换成最近的下标，越界夹住", () => {
    const g = chainGeometry([{ values: [1, 2, 3], onsetIndex: null, marks: [] }], 3, 216, 60)!;
    expect(g.indexAt(8)).toBe(0);
    expect(g.indexAt(108)).toBe(1);
    expect(g.indexAt(9999)).toBe(2);
    expect(g.indexAt(-50)).toBe(0);
  });

  it("太窄或没有点时不画", () => {
    expect(chainGeometry([{ values: [1, 2], onsetIndex: null, marks: [] }], 2, 40, 60)).toBeNull();
    expect(chainGeometry([], 5, 400, 60)).toBeNull();
  });
});
