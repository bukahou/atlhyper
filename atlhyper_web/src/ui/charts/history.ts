/**
 * 主控存着的历史（按小时、按天一格）怎么画的几何（纯函数）：线是每格的平均，淡的一条带是最低到最高。
 * 一格从它的起点画到终点；没有数的格子不连过去，⛔ 不当成 0。
 */
import { niceMax, niceMaxBinary, type AxisScale, type TimeSpan } from "./timechart";

export interface HistoryCell {
  /** 这一格从什么时候起（毫秒） */
  t: number;
  /** 平均 */
  v: number;
  lo?: number;
  hi?: number;
  /** 一天里只有几个小时有数；满一天的没有 */
  hours?: number;
}

interface StoredPoint {
  timestamp: string;
  value: number;
  min?: number;
  max?: number;
  hours?: number;
}

export const storedCells = (points: StoredPoint[] | undefined): HistoryCell[] =>
  (points ?? []).map((p) => ({ t: Date.parse(p.timestamp), v: p.value, ...(p.min !== undefined && { lo: p.min }), ...(p.max !== undefined && { hi: p.max }), ...(p.hours !== undefined && { hours: p.hours }) }));

/** 相邻两格隔了不止一格就断开 */
export function cellRuns(cells: HistoryCell[], stepMs: number): HistoryCell[][] {
  const runs: HistoryCell[][] = [];
  cells.forEach((c, i) => {
    if (i > 0 && c.t - cells[i - 1].t < stepMs * 1.5) runs[runs.length - 1].push(c);
    else runs.push([c]);
  });
  return runs;
}

/** 某一刻落在哪一格；没有指着哪一刻时是最近一格，那一格没有数时为 undefined */
export function cellAt(cells: HistoryCell[], t: number | null, stepMs: number): HistoryCell | undefined {
  return t === null ? cells[cells.length - 1] : cells.find((c) => c.t <= t && t < c.t + stepMs);
}

export interface HistoryGeometry {
  /** 每条线、每条带，与给的次序一样；没有最低最高的带为空串 */
  lines: string[];
  bands: string[];
  /** 左边还没有数的那一截到哪里为止 */
  blankTo: number;
  yTicks: { v: number; y: number }[];
  xTicks: { t: number; x: number }[];
  bottom: number;
  /** 某一刻在哪里（竖标记用）；不在图里为 null */
  xOf: (t: number) => number | null;
  /** 从 t 起的那一格的正中间；不在图里为 null */
  xAt: (t: number) => number | null;
  /** 某个横坐标是从哪一刻起的那一格 */
  cellAtX: (x: number) => number;
}

/** 上面留给最高那条刻度，下面留给时刻（与 areaGeometry 一样） */
const TOP = 8;
const AXIS = 20;

export function historyGeometry(series: HistoryCell[][], width: number, height: number, opts: { stepMs: number; span: TimeSpan; yMax?: number; scale?: AxisScale }): HistoryGeometry | null {
  const { stepMs, span } = opts;
  const starts = [...new Set(series.flatMap((cells) => cells.map((c) => c.t)))].sort((a, b) => a - b);
  if (starts.length === 0 || width <= 0) return null;
  const top = Math.max(...series.flatMap((cells) => cells.map((c) => Math.max(c.v, c.hi ?? 0))));
  const max = opts.yMax ?? (opts.scale === "binary" ? niceMaxBinary : niceMax)(top);
  const bottom = height - AXIS;
  const x = (t: number) => Math.min(Math.max((t - span.from) / (span.to - span.from), 0), 1) * width;
  const y = (v: number) => bottom - (Math.min(Math.max(v, 0), max) / max) * (bottom - TOP);
  // 一段：从第一格的起点，经过每格的正中间，到最后一格的终点
  const path = (run: HistoryCell[], pick: (c: HistoryCell) => number) => {
    const last = run[run.length - 1];
    const middles = run.length > 1 ? run.map((c): [number, number] => [c.t + stepMs / 2, pick(c)]) : [];
    const corners: [number, number][] = [[run[0].t, pick(run[0])], ...middles, [last.t + stepMs, pick(last)]];
    return corners.map(([t, v]) => `${x(t).toFixed(1)},${y(v).toFixed(1)}`);
  };
  return {
    lines: series.map((cells) => cellRuns(cells, stepMs).map((run) => `M${path(run, (c) => c.v).join("L")}`).join("")),
    bands: series.map((cells) =>
      cells.some((c) => c.hi !== undefined)
        ? cellRuns(cells, stepMs).map((run) => `M${path(run, (c) => c.hi ?? c.v).join("L")}L${path(run, (c) => c.lo ?? c.v).reverse().join("L")}Z`).join("")
        : ""),
    blankTo: x(starts[0]),
    yTicks: [max / 2, max].map((v) => ({ v, y: y(v) })),
    xTicks: [1 / 6, 1 / 2, 5 / 6].map((f) => ({ t: span.from + (span.to - span.from) * f, x: width * f })),
    bottom,
    xOf: (t) => (t < span.from || t > span.to ? null : x(t)),
    xAt: (t) => (t + stepMs <= span.from || t >= span.to ? null : (x(t) + x(t + stepMs)) / 2),
    cellAtX: (px) => {
      const t = span.from + (px / width) * (span.to - span.from);
      // 先看落在哪一格里：今天那一格只有几小时宽，按离正中间多远算会总是归到昨天
      return starts.find((s) => s <= t && t < s + stepMs) ?? starts.reduce((best, s) => (Math.abs(s + stepMs / 2 - t) < Math.abs(best + stepMs / 2 - t) ? s : best));
    },
  };
}

/** 刚装上、有数的还不到选的那一段的三分之一：图从近一点画起，空着的最多占三分之二（至少画七格） */
export function drawnSpan(start: string, end: string, dataFrom: string | undefined, stepMs: number): TimeSpan & { shortened: boolean } {
  const [from, to] = [Date.parse(start), Date.parse(end)];
  const since = dataFrom === undefined ? from : Date.parse(dataFrom);
  const near = to - Math.max((to - since) * 3, stepMs * 7);
  return near > from ? { from: near, to, shortened: true } : { from, to, shortened: false };
}
