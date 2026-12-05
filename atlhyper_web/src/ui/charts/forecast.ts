/**
 * 容量预测图的几何（纯函数）：左边是每天的最大用量（实线 + 面积），右边是照现在的涨法往后推（虚线），
 * 阴影是 80% 可能的范围；横线是满线（默认 100%，节点系统盘按后端给的 fullPct）与告警线。数据都由后端给，这里只换算坐标。
 */
import { CHART_PAD } from "./timechart";

export interface ForecastDay {
  day: string; // YYYY-MM-DD（UTC）
  value: number;
}

export interface ForecastProjectionDay extends ForecastDay {
  low: number;
  high: number;
}

export interface ForecastHoverPoint {
  x: number;
  y: number;
  day: string;
  value: number;
  /** 往后推的点才有 */
  low?: number;
  high?: number;
  past: boolean;
}

export interface ForecastGeometry {
  plot: { left: number; right: number; top: number; bottom: number };
  histLine: string;
  histArea: string;
  projLine: string;
  cone: string;
  now: { x: number; y: number };
  fullY: number;
  alertY: number | null;
  /** 中间估计第一次到满的位置；推到的范围里没满为 null */
  fullX: number | null;
  yTicks: { y: number; v: number }[];
  xTicks: { x: number; day: string }[];
  points: ForecastHoverPoint[];
}

const DAY = 86_400_000;
/** 纵轴到 110%：满线不贴着顶边 */
const Y_TOP = 110;

const ms = (day: string) => Date.parse(`${day}T00:00:00Z`);

export function forecastGeometry(history: ForecastDay[], projection: ForecastProjectionDay[], alertLine: number | null, width: number, height: number, fullLine = 100): ForecastGeometry | null {
  const hist = history.filter((p) => Number.isFinite(p.value) && Number.isFinite(ms(p.day)));
  const proj = projection.filter((p) => Number.isFinite(p.value) && Number.isFinite(ms(p.day)));
  if (hist.length === 0 || hist.length + proj.length < 2 || width <= CHART_PAD.left + CHART_PAD.right) return null;
  const plot = { left: CHART_PAD.left - 20, right: width - CHART_PAD.right - 6, top: CHART_PAD.top + 10, bottom: height - CHART_PAD.bottom };
  const t0 = ms(hist[0].day);
  const t1 = ms((proj.length ? proj[proj.length - 1] : hist[hist.length - 1]).day);
  const x = (day: string) => plot.left + (t1 === t0 ? 0 : ((ms(day) - t0) / (t1 - t0)) * (plot.right - plot.left));
  const y = (v: number) => plot.bottom - (Math.min(Math.max(v, 0), Y_TOP) / Y_TOP) * (plot.bottom - plot.top);
  const pt = (d: ForecastDay) => `${x(d.day).toFixed(1)},${y(d.value).toFixed(1)}`;

  const last = hist[hist.length - 1];
  const histLine = "M" + hist.map(pt).join("L");
  const histArea = `${histLine}L${x(last.day).toFixed(1)},${plot.bottom}L${x(hist[0].day).toFixed(1)},${plot.bottom}Z`;
  const projPts = proj.length ? [last, ...proj] : [];
  const projLine = projPts.length ? "M" + projPts.map(pt).join("L") : "";
  const cone = proj.length
    ? "M" +
      [{ day: last.day, value: last.value }, ...proj.map((p) => ({ day: p.day, value: p.high }))].map(pt).join("L") +
      "L" +
      [...proj.map((p) => ({ day: p.day, value: p.low })).reverse(), { day: last.day, value: last.value }].map(pt).join("L") +
      "Z"
    : "";
  const firstFull = proj.find((p) => p.value >= fullLine);

  const points: ForecastHoverPoint[] = [
    ...hist.map((p) => ({ x: x(p.day), y: y(p.value), day: p.day, value: p.value, past: true })),
    ...proj.map((p) => ({ x: x(p.day), y: y(p.value), day: p.day, value: p.value, low: p.low, high: p.high, past: false })),
  ];
  const span = Math.round((t1 - t0) / DAY);
  const tickDays = span <= 0 ? [hist[0].day] : [0, 0.25, 0.5, 0.75, 1].map((f) => new Date(t0 + Math.round(span * f) * DAY).toISOString().slice(0, 10));
  return {
    plot,
    histLine,
    histArea,
    projLine,
    cone,
    now: { x: x(last.day), y: y(last.value) },
    fullY: y(fullLine),
    alertY: alertLine !== null && alertLine > 0 && alertLine < fullLine ? y(alertLine) : null,
    fullX: firstFull ? x(firstFull.day) : null,
    yTicks: [0, 25, 50, 75, 100].map((v) => ({ y: y(v), v })),
    xTicks: Array.from(new Set(tickDays)).map((day) => ({ x: x(day), day })),
    points,
  };
}

/** 离 px 最近的点 */
export function nearestForecastPoint(points: ForecastHoverPoint[], px: number): number {
  let best = 0;
  for (let i = 1; i < points.length; i++) if (Math.abs(points[i].x - px) < Math.abs(points[best].x - px)) best = i;
  return best;
}
