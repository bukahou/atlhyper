/** 日志那条细柱图的算法：每格多高、红的占多少；拖过的几格是哪一段时间 */
import type { LogLevelCounts } from "@/types/model/log";

interface StripBar {
  total: number;
  error: number;
  /** 占整条高度的百分之几；有日志的至少看得见 */
  height: number;
  /** 红的占这一格的百分之几；有错的至少看得见 */
  errorShare: number;
}

const VISIBLE = 8;

export function stripBars(points: LogLevelCounts[]): StripBar[] {
  const totals = points.map((p) => p.error + p.warn + p.info + p.other);
  const max = Math.max(1, ...totals);
  return points.map((p, i) => ({
    total: totals[i],
    error: p.error,
    height: totals[i] === 0 ? 0 : Math.max(VISIBLE, (totals[i] / max) * 100),
    errorShare: p.error === 0 ? 0 : Math.max(25, (p.error / totals[i]) * 100),
  }));
}

/** 从第几格拖到第几格 → 起止。只点了一下（没有拖）的不算；最后一格到时间窗的末尾为止 */
export function pickedSpan(times: string[], [a, b]: [number, number], windowEnd: string | undefined, stepMs: number): { from: string; to: string } | null {
  if (a === b) return null;
  const [first, last] = [Math.min(a, b), Math.max(a, b)];
  const to = times[last + 1] ?? windowEnd ?? new Date(Date.parse(times[last]) + stepMs).toISOString();
  return { from: times[first], to };
}
