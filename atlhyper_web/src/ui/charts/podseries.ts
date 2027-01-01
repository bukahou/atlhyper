/**
 * Pod 资源曲线卡片的标题下那句、右上角的数与画的线。数据形态、上限比例、数据停没停都是后端给的，这里只挑出来写成话。
 * 工作负载（多个 Pod）：线与右上角是最高的 Pod，标题下写最后一格的平均；单个 Pod：线与右上角是它自己的值，标题下写占上限多少。
 */
import type { PodSeriesView } from "@/api/pod-series";
import { fill } from "@/lib/format/template";
import type { TimePoint } from "./timechart";

export type PodSeriesScope = "workload" | "pod";

/** 用到的文案（取自 t.ui.podSeries） */
export interface PodSeriesTexts {
  sub: string;
  subStale: string;
  noLimit: string;
  podStale: string;
  limitShare: string;
}

/** 数据停了（后端判 stale 且有最后一点）时写停在几点，不写最后一格的平均或比例；没设上限时补一句 */
export function podSeriesHeadline(
  view: PodSeriesView | undefined,
  scope: PodSeriesScope,
  texts: PodSeriesTexts,
  format: (v: number) => string,
  clock: (iso: string) => string,
): { sub: string; value?: string } {
  const last = view && view.points.length > 0 ? view.points[view.points.length - 1] : undefined;
  const parts: string[] = [];
  if (view?.freshness.stale && view.freshness.lastAt) {
    parts.push(fill(scope === "pod" ? texts.podStale : texts.subStale, { time: clock(view.freshness.lastAt) }));
  } else if (last && scope === "workload") {
    parts.push(fill(texts.sub, { avg: format(last.value) }));
  } else if (last && last.limitRatio !== null) {
    parts.push(fill(texts.limitShare, { pct: last.limitRatio }));
  }
  if (view && view.limit === null) parts.push(texts.noLimit);
  return { sub: parts.join(" · "), value: last ? format(scope === "pod" ? last.value : last.max) : undefined };
}

/** 画的线：工作负载画最高的 Pod，单个 Pod 画它自己的值 */
export function podSeriesLine(view: PodSeriesView, scope: PodSeriesScope): TimePoint[] {
  return view.points.map((pt) => ({ t: Date.parse(pt.at), v: scope === "pod" ? pt.value : pt.max }));
}
