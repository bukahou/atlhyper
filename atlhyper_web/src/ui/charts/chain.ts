/**
 * 故障链的几何（纯函数）：每一环一条带，带里一条线；缺的点把线断开。
 * 每条带的纵轴各自从 0 到「好看」的上限（百分比类给 100），只为画得下，不做判断。
 */
import { niceMax } from "./timechart";

export interface ChainLaneInput {
  values: (number | null)[];
  /** 纵轴上限；不给时取这一环的最大值往上取整 */
  yMax?: number;
  onsetIndex: number | null;
  marks: number[];
}

export interface ChainLaneGeometry {
  top: number;
  /** 有数据时的线与面积（缺点处断开成几段） */
  line: string;
  area: string;
  /** 起点（异常开始）的位置；没有起点或那一点没有数据时 y 落在带的中线 */
  onset: { x: number; y: number } | null;
  marks: number[];
}

export interface ChainGeometry {
  lanes: ChainLaneGeometry[];
  /** 起点按时间连起来的虚线（不到两个起点时为空串） */
  propagation: string;
  x: (i: number) => number;
  /** 指针横坐标 → 最近的时间点下标 */
  indexAt: (px: number) => number;
  plotHeight: number;
}

const PAD_X = 8;

export function chainGeometry(lanes: ChainLaneInput[], n: number, width: number, rowH: number): ChainGeometry | null {
  if (n < 2 || width < 80 || lanes.length === 0) return null;
  const x = (i: number) => PAD_X + (i / (n - 1)) * (width - PAD_X * 2);
  const out: ChainLaneGeometry[] = lanes.map((l, k) => {
    const top = k * rowH;
    const pt = Math.round(rowH * 0.24);
    const pb = Math.round(rowH * 0.14);
    const h = rowH - pt - pb;
    const base = top + pt + h;
    const present = l.values.filter((v): v is number => v !== null && Number.isFinite(v));
    const max = l.yMax ?? niceMax(present.length ? Math.max(...present) : 0);
    const y = (v: number) => base - (Math.min(Math.max(v, 0), max) / max) * h;
    const runs: { i: number; v: number }[][] = [];
    let run: { i: number; v: number }[] = [];
    l.values.forEach((v, i) => {
      if (v === null || !Number.isFinite(v)) {
        if (run.length) runs.push(run);
        run = [];
      } else run.push({ i, v });
    });
    if (run.length) runs.push(run);
    const seg = (r: { i: number; v: number }[]) => "M" + r.map((p) => `${x(p.i).toFixed(1)},${y(p.v).toFixed(1)}`).join("L");
    const line = runs.filter((r) => r.length > 1).map(seg).join("");
    const area = runs
      .filter((r) => r.length > 1)
      .map((r) => `${seg(r)}L${x(r[r.length - 1].i).toFixed(1)},${base}L${x(r[0].i).toFixed(1)},${base}Z`)
      .join("");
    let onset: ChainLaneGeometry["onset"] = null;
    if (l.onsetIndex !== null && l.onsetIndex >= 0 && l.onsetIndex < n) {
      const v = l.values[l.onsetIndex];
      onset = { x: x(l.onsetIndex), y: v === null || v === undefined ? top + rowH / 2 : y(v) };
    }
    return { top, line, area, onset, marks: l.marks.filter((i) => i >= 0 && i < n).map(x) };
  });
  const points = out.flatMap((l) => (l.onset ? [l.onset] : [])).sort((a, b) => a.x - b.x);
  const propagation = points.length > 1 ? "M" + points.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join("L") : "";
  const indexAt = (px: number) => Math.max(0, Math.min(n - 1, Math.round(((px - PAD_X) / (width - PAD_X * 2)) * (n - 1))));
  return { lanes: out, propagation, x, indexAt, plotHeight: rowH * lanes.length };
}
