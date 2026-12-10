/**
 * 堆叠柱的几何（纯函数）：每个时间点一根柱，从下往上按给定的层次叠；纵轴从 0 到「好看」的上限。
 */
import { niceMax } from "./timechart";

export interface BarSeg {
  key: string;
  y: number;
  h: number;
}

export interface BarsGeometry {
  bars: { x: number; w: number; segs: BarSeg[]; total: number }[];
  max: number;
}

export function barsGeometry(points: Record<string, number>[], layers: string[], width: number, height: number): BarsGeometry | null {
  if (points.length === 0) return null;
  const totals = points.map((p) => layers.reduce((s, k) => s + (p[k] ?? 0), 0));
  const max = niceMax(Math.max(...totals));
  const slot = width / points.length;
  const w = Math.max(1, slot * 0.72);
  const bars = points.map((p, i) => {
    let base = height;
    const segs: BarSeg[] = [];
    for (const k of layers) {
      const v = p[k] ?? 0;
      if (v <= 0) continue;
      const h = (v / max) * height;
      base -= h;
      segs.push({ key: k, y: base, h });
    }
    return { x: i * slot + (slot - w) / 2, w, segs, total: totals[i] };
  });
  return { bars, max };
}
