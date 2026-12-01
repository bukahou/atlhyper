/**
 * 散点的几何（纯函数）：横轴是时间（最早到最晚），纵轴从 0 到「好看」的上限。
 */
import { niceMax } from "./timechart";

export interface ScatterInput {
  t: number; // 毫秒时间戳
  v: number;
}

export function scatterGeometry(points: ScatterInput[], width: number, height: number): { xy: { x: number; y: number }[]; max: number; t0: number; t1: number } | null {
  if (points.length === 0) return null;
  const ts = points.map((p) => p.t);
  const t0 = Math.min(...ts);
  const t1 = Math.max(...ts);
  const span = t1 - t0 || 1;
  const max = niceMax(Math.max(...points.map((p) => p.v)));
  const xy = points.map((p) => ({ x: points.length === 1 ? width / 2 : ((p.t - t0) / span) * width, y: height - (p.v / max) * height }));
  return { xy, max, t0, t1 };
}
