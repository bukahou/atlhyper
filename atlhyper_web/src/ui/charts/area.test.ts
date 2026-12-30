import { describe, expect, it } from "vitest";
import { areaGeometry, valueAt } from "./area";

const pts = (...v: number[]) => v.map((x, i) => ({ t: i * 60_000, v: x }));
/** 路径里各点的纵坐标 */
const ys = (d: string) => d.slice(1).split("L").map((p) => Number(p.replace("Z", "").split(",")[1]));

describe("叠加面积图", () => {
  it("后一层叠在前一层上面，最上面那条边是合计", () => {
    const g = areaGeometry([pts(20, 40), pts(10, 20)], 200, 128, { yMax: 100 })!;
    // 下边 108、上边 8：每 1% 一个像素
    expect(ys(g.areas[0]).slice(0, 2)).toEqual([88, 68]);
    expect(ys(g.areas[1])).toEqual([78, 48, 68, 88]); // 上沿从左到右，下沿从右回到左
    expect(ys(g.top)).toEqual([78, 48]);
  });
  it("有一层缺了这一刻：这一刻不画，不当成 0", () => {
    const g = areaGeometry([pts(20, 40, 60), [pts(10)[0], { t: 120_000, v: 30 }]], 200, 128, { yMax: 100 })!;
    expect(g.times).toEqual([0, 120_000]);
  });
  it("横着铺满；给了那一段时间就照它画，没有数的一头空着", () => {
    expect(areaGeometry([pts(1, 2)], 300, 128)!.xs).toEqual([0, 300]);
    expect(areaGeometry([pts(1, 2)], 300, 128, { span: { from: -60_000, to: 120_000 } })!.xs).toEqual([100, 200]);
  });
  it("平时的范围与参考线都画得进图里", () => {
    const g = areaGeometry([pts(10, 20)], 200, 128, { band: { low: 0, high: 71 }, ref: 50 })!;
    expect(g.yTicks[1].v).toBe(100);
    expect(g.band).toEqual({ top: 37, bottom: 108 });
    expect(g.refY).toBe(58);
    expect(areaGeometry([pts(10, 20)], 200, 128)).toMatchObject({ band: null, refY: null });
  });
  it("另画的细线也算进纵轴的上限；不足两个点不画图", () => {
    expect(areaGeometry([pts(50, 50)], 200, 128, { lines: [pts(71, 60)] })!.yTicks[1].v).toBe(100);
    expect(areaGeometry([pts(50)], 200, 128)).toBeNull();
    expect(areaGeometry([pts(1, 2)], 200, 128, { lines: [pts(1), pts(1, 2)] })!.lines.map((l) => l === "")).toEqual([true, false]);
    expect(areaGeometry([[], []], 200, 128)).toBeNull();
  });
});

describe("某一刻的值", () => {
  it("没指时是最近的一个；指了是离它最近的；那一段没有数的说不出", () => {
    expect(valueAt(pts(1, 2, 3), null)).toBe(3);
    expect(valueAt(pts(1, 2, 3), 70_000)).toBe(2);
    expect(valueAt(pts(1, 2, 3), 600_000)).toBeUndefined();
    expect(valueAt([], null)).toBeUndefined();
  });
});
