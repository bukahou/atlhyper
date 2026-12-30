/**
 * 铺满一格的叠加面积图的几何（纯函数）：几层从下往上叠，坐标轴的字画在图里，左右不留边。
 * 几层的时刻不一样时只画都有的那些：缺了的一层不当成 0。
 */
import { niceMax, niceMaxBinary, type AxisScale, type TimePoint, type TimeSpan, type UsualBand } from "./timechart";

export interface AreaGeometry {
  /** 每层的面积，与给的次序一样（第一层在最下面） */
  areas: string[];
  /** 最上面那条边 */
  top: string;
  /** 另画的细线（如每格的最高），与给的次序一样；不足两个点为空串 */
  lines: string[];
  /** 平时的范围那条横带；参考线（如目标）的高度。没有给为 null */
  band: { top: number; bottom: number } | null;
  refY: number | null;
  xs: number[];
  times: number[];
  yTicks: { v: number; y: number }[];
  xTicks: { t: number; x: number }[];
  bottom: number;
  xAt: (t: number) => number | null;
}

/** 上面留给最高那条刻度，下面留给时刻 */
const TOP = 8;
const AXIS = 20;

/** 几层都有的时刻，按先后 */
function sharedTimes(layers: TimePoint[][]): number[] {
  const rest = layers.slice(1).map((l) => new Set(l.map((p) => p.t)));
  return (layers[0] ?? []).filter((p) => Number.isFinite(p.t) && Number.isFinite(p.v) && rest.every((s) => s.has(p.t))).map((p) => p.t);
}

export interface AreaOptions {
  yMax?: number;
  scale?: AxisScale;
  span?: TimeSpan;
  lines?: TimePoint[][];
  band?: UsualBand;
  /** 参考线的值 */
  ref?: number;
}

export function areaGeometry(layers: TimePoint[][], width: number, height: number, opts: AreaOptions = {}): AreaGeometry | null {
  const times = sharedTimes(layers);
  if (times.length < 2 || width <= 0) return null;
  const values = layers.map((l) => {
    const at = new Map(l.map((p) => [p.t, p.v]));
    return times.map((t) => Math.max(at.get(t) ?? 0, 0));
  });
  const sums = times.map((_, i) => values.reduce((s, v) => s + v[i], 0));
  const extra = (opts.lines ?? []).map((l) => l.filter((p) => Number.isFinite(p.v)));
  const nice = opts.scale === "binary" ? niceMaxBinary : niceMax;
  const max = opts.yMax ?? nice(Math.max(...sums, ...extra.flat().map((p) => p.v), opts.band?.high ?? 0, opts.ref ?? 0));
  const t0 = Math.min(times[0], opts.span?.from ?? Infinity);
  const t1 = Math.max(times[times.length - 1], opts.span?.to ?? -Infinity);
  const bottom = height - AXIS;
  const x = (t: number) => (t1 === t0 ? 0 : ((t - t0) / (t1 - t0)) * width);
  const y = (v: number) => bottom - (Math.min(v, max) / max) * (bottom - TOP);
  const xs = times.map(x);
  const path = (vs: number[]) => vs.map((v, i) => `${xs[i].toFixed(1)},${y(v).toFixed(1)}`);
  let base = times.map(() => 0);
  const areas = values.map((v) => {
    const upper = base.map((b, i) => b + v[i]);
    const d = `M${path(upper).join("L")}L${path(base).reverse().join("L")}Z`;
    base = upper;
    return d;
  });
  return {
    areas,
    top: `M${path(sums).join("L")}`,
    lines: extra.map((l) => (l.length < 2 ? "" : `M${l.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join("L")}`)),
    band: opts.band ? { top: y(opts.band.high), bottom: y(Math.max(opts.band.low, 0)) } : null,
    refY: opts.ref === undefined ? null : y(opts.ref),
    xs,
    times,
    yTicks: [max / 2, max].map((v) => ({ v, y: y(v) })),
    xTicks: [1 / 6, 1 / 2, 5 / 6].map((f) => ({ t: t0 + (t1 - t0) * f, x: width * f })),
    bottom,
    xAt: (t) => (t < t0 || t > t1 ? null : x(t)),
  };
}

/** 一条曲线在某个时刻的值：最近的那个点；隔得比两格还远（那一段没有数）为 undefined */
export function valueAt(points: TimePoint[], t: number | null): number | undefined {
  if (points.length === 0) return undefined;
  if (t === null) return points[points.length - 1].v;
  let best = points[0];
  for (const p of points) if (Math.abs(p.t - t) < Math.abs(best.t - t)) best = p;
  const step = points.length > 1 ? (points[points.length - 1].t - points[0].t) / (points.length - 1) : Infinity;
  return Math.abs(best.t - t) <= step * 2 ? best.v : undefined;
}
