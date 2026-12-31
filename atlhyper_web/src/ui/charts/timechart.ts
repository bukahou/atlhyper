/**
 * 时间折线图的几何（纯函数）：点 → 路径、刻度、坐标换算。
 * 纵轴从 0 开始；上限取给定的 yMax（百分比类给 100），否则取数据最大值（与参考线）往上取整到「好看」的数。
 */
export interface TimePoint {
  t: number; // 毫秒时间戳
  v: number;
}

export interface TimeChartGeometry {
  line: string;
  area: string;
  yTicks: { y: number; v: number }[];
  xTicks: { x: number; t: number }[];
  /** 每个点的屏幕坐标（悬停找最近的点用） */
  coords: { x: number; y: number }[];
  plot: { left: number; right: number; top: number; bottom: number };
  /** 参考线（如上限）的纵坐标；没给或在纵轴之外时为 null */
  refY: number | null;
  /** 附加线（如 P50 / P99）的路径，与 extra 一一对应；不足两个点的为空串 */
  extraLines: string[];
  /** 时刻 → 横坐标；在时间轴之外为 null（竖标记用） */
  xAt: (t: number) => number | null;
  /** 平时的范围（带）的上下沿纵坐标；没给时为 null */
  band: { top: number; bottom: number } | null;
  /** 参考线与平时范围的说明写在哪（文字基线的纵坐标），互不重叠；没画的为 null */
  labels: LineLabels;
}

export interface LineLabels {
  refLabelY: number | null;
  bandLabelY: number | null;
}

/** 平时的范围（后端算好的上下沿，与曲线同一单位） */
export interface UsualBand {
  low: number;
  high: number;
}

export const CHART_PAD = { left: 64, right: 8, top: 8, bottom: 22 };

/** 往上取到 1 / 2 / 2.5 / 5 × 10^n */
export function niceMax(v: number): number {
  if (!(v > 0)) return 1;
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 2.5, 5, 10]) if (v <= m * p) return m * p;
  return 10 * p;
}

/** 二进制单位（KiB / MiB / GiB）的轴：往上取到 2 的幂，上限与中间那一格按 1024 进位都是整数（512 MiB、1 GiB） */
export function niceMaxBinary(v: number): number {
  if (!(v > 0)) return 1;
  let top = 1;
  while (top < v) top *= 2;
  return top;
}

/** 纵轴怎么取整：decimal = 1 / 2 / 2.5 / 5 × 10^n；binary = 2 的幂（按 1024 进位显示的字节数） */
export type AxisScale = "decimal" | "binary";

/** 两行说明的基线至少隔这么多（11px 的字加一点空） */
export const LABEL_GAP = 14;

/**
 * 参考线（目标、上限）与平时范围的说明写在哪：各自写在自己的线上面，写不下（太靠上）就写到线下面。
 * 两条线挨着时挪开平时范围的那一行，依次试带的上沿之上、带里、带的下沿之下、参考线说明的下一行与上一行，优先不压在参考线上。
 */
export function placeLineLabels(plot: { top: number; bottom: number }, refY: number | null, band: { top: number; bottom: number } | null): LineLabels {
  const min = plot.top + 8;
  const max = plot.bottom;
  const above = (y: number) => (y - 4 >= min ? y - 4 : y + 13);
  const refLabelY = refY === null ? null : above(refY);
  if (!band) return { refLabelY, bandLabelY: null };
  if (refY === null || refLabelY === null) return { refLabelY, bandLabelY: above(band.top) };
  const fits = [band.top - 4, band.top + 13, band.bottom + 13, refLabelY + LABEL_GAP, refLabelY - LABEL_GAP].filter((y) => y >= min && y <= max && Math.abs(y - refLabelY) >= LABEL_GAP);
  const clear = fits.find((y) => refY <= y - 10 || refY >= y + 3);
  return { refLabelY, bandLabelY: clear ?? fits[0] ?? refLabelY + LABEL_GAP };
}

/** 所看的那一段时间（毫秒） */
export interface TimeSpan {
  from: number;
  to: number;
}

/** breakMs：相邻两点隔得比它还久时断开，不连成一条线 */
export function timeChartGeometry(points: TimePoint[], width: number, height: number, yMax?: number, refValue?: number, extra: TimePoint[][] = [], band?: UsualBand, scale: AxisScale = "decimal", span?: TimeSpan, breakMs = Infinity): TimeChartGeometry | null {
  const pts = points.filter((p) => Number.isFinite(p.v) && Number.isFinite(p.t));
  if (pts.length < 2 || width <= CHART_PAD.left + CHART_PAD.right) return null;
  const plot = { left: CHART_PAD.left, right: width - CHART_PAD.right, top: CHART_PAD.top, bottom: height - CHART_PAD.bottom };
  // 横轴照所看的那一段时间画，没有数据的那一头空着；点超出这一段时照点的来
  const t0 = Math.min(pts[0].t, span?.from ?? Infinity);
  const t1 = Math.max(pts[pts.length - 1].t, span?.to ?? -Infinity);
  const extraPts = extra.map((line) => line.filter((p) => Number.isFinite(p.v) && Number.isFinite(p.t)));
  const nice = scale === "binary" ? niceMaxBinary : niceMax;
  const top = yMax ?? nice(Math.max(...pts.map((p) => p.v), ...extraPts.flat().map((p) => p.v), refValue ?? 0, band?.high ?? 0));
  const x = (t: number) => plot.left + (t1 === t0 ? 0 : ((t - t0) / (t1 - t0)) * (plot.right - plot.left));
  const y = (v: number) => plot.bottom - (Math.min(Math.max(v, 0), top) / top) * (plot.bottom - plot.top);
  const coords = pts.map((p) => ({ x: x(p.t), y: y(p.v) }));
  const starts = pts.flatMap((p, i) => (i === 0 || p.t - pts[i - 1].t > breakMs ? [i] : []));
  const runs = starts.map((from, i) => {
    const run = coords.slice(from, starts[i + 1]);
    return run.length === 1 && starts.length > 1 ? [run[0], run[0]] : run; // 单独一点画成一个圆头的点
  });
  const lines = runs.map((run) => "M" + run.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join("L"));
  const line = lines.join("");
  const area = lines.map((d, i) => `${d}L${runs[i][runs[i].length - 1].x.toFixed(1)},${plot.bottom}L${runs[i][0].x.toFixed(1)},${plot.bottom}Z`).join("");
  const yTicks = [0, top / 2, top].map((v) => ({ v, y: y(v) }));
  const xTicks = [0, 1 / 3, 2 / 3, 1].map((f) => {
    const t = t0 + (t1 - t0) * f;
    return { t, x: x(t) };
  });
  const refY = refValue !== undefined && refValue >= 0 && refValue <= top ? y(refValue) : null;
  const extraLines = extraPts.map((line) => (line.length < 2 ? "" : "M" + line.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join("L")));
  const bandY = band ? { top: y(band.high), bottom: y(band.low) } : null;
  // 竖标记（发布）：时间轴以外的不画
  const xAt = (t: number) => (t < t0 || t > t1 ? null : x(t));
  return { line, area, yTicks, xTicks, coords, plot, refY, extraLines, band: bandY, labels: placeLineLabels(plot, refY, bandY), xAt };
}

/** 离 x 最近的点的下标 */
export function nearestIndex(coords: { x: number }[], x: number): number {
  let best = 0;
  for (let i = 1; i < coords.length; i++) if (Math.abs(coords[i].x - x) < Math.abs(coords[best].x - x)) best = i;
  return best;
}

/** 后端给的平时范围 → 要画的带：还在学（点数不够）或没有基线时不画 */
export function drawableBand(range: { low: number; high: number; learning: boolean } | null | undefined): UsualBand | undefined {
  if (!range || range.learning) return undefined;
  return { low: range.low, high: range.high };
}
