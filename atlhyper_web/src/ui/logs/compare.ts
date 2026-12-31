/**
 * 柱图下面对照的那条线（纯函数）：按时刻摆在与柱图同一段时间里。没有请求的那几格后端不给，线在那里断开，不拉直连过去。
 */
export interface ComparePoint {
  t: number;
  v: number;
}

/** 曲线最细一分钟一格；柱子可以更窄（看最近 15 分钟时半分钟一根） */
const FINEST_STEP = 60_000;

/**
 * 曲线一格多宽：取挨得最近的两格差多少，不宽过一根柱子（曲线的格不比柱子粗）。
 * 请求隔几个小时才有一次时，挨得最近的两格也差几个小时：那是没有请求，不是一格那么宽。
 */
function stepOf(points: ComparePoint[], barMs: number): number {
  const gaps = points.slice(1).map((p, i) => p.t - points[i].t).filter((d) => d > 0);
  return Math.min(...gaps, Math.max(barMs, FINEST_STEP));
}

/** 一段连着的一条线；只有一格的一段画那一格那么宽。这段时间之外的不画，一格都没有时为空 */
export function compareLines(all: ComparePoint[], span: { from: number; to: number }, barMs: number, width = 1000, height = 38): string[] {
  const step = stepOf(all, barMs);
  const points = all.filter((p) => p.t + step > span.from && p.t < span.to);
  if (points.length === 0 || span.to <= span.from) return [];
  const max = Math.max(...points.map((p) => p.v)) || 1;
  const x = (t: number) => ((Math.min(Math.max(t, span.from), span.to) - span.from) / (span.to - span.from)) * width;
  const y = (v: number) => (height - 2 - (v / max) * (height - 4)).toFixed(1);
  const runs: ComparePoint[][] = [];
  points.forEach((p, i) => {
    if (i > 0 && p.t - points[i - 1].t < step * 1.5) runs[runs.length - 1].push(p);
    else runs.push([p]);
  });
  return runs.map((run) =>
    run.length === 1
      ? `M${x(run[0].t).toFixed(1)},${y(run[0].v)}L${x(run[0].t + step).toFixed(1)},${y(run[0].v)}`
      : "M" + run.map((p) => `${x(p.t + step / 2).toFixed(1)},${y(p.v)}`).join("L"),
  );
}
