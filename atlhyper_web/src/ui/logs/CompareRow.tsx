"use client";

/** 选了服务时对照它的 P95，与上面的柱图同一段时间、左右对齐（只是并排对照，不合并数据）；说不出来、这段时间没有请求的不占地方 */
import { useI18n } from "@/i18n/context";
import type { LogHistogramResult } from "@/types/model/log";
import { fill } from "@/lib/format/template";
import { compareLines } from "./compare";

const WIDTH = 1000;
const HEIGHT = 38;

export function CompareRow({ service, points, histogram }: { service: string; points: { timestamp: string; p95Ms?: number }[] | undefined; histogram: LogHistogramResult | undefined }) {
  const { t } = useI18n();
  const bars = histogram?.points ?? [];
  if (!points || !histogram || bars.length === 0) return null;
  const from = Date.parse(bars[0].timestamp);
  const span = { from, to: from + bars.length * histogram.intervalMs };
  const timed = points.flatMap((p) => ((p.p95Ms ?? 0) > 0 ? [{ t: Date.parse(p.timestamp), v: p.p95Ms! }] : []));
  const lines = compareLines(timed, span, histogram.intervalMs, WIDTH, HEIGHT);
  if (lines.length === 0) return null;
  return (
    <div className="c12 alignrow">
      <span>{fill(t.ui.logs.compare, { service })}</span>
      <svg className="spark" viewBox={`0 0 ${WIDTH} ${HEIGHT}`} preserveAspectRatio="none" aria-hidden="true">
        {lines.map((d) => <path key={d} d={d} fill="none" style={{ stroke: "var(--series)" }} strokeWidth={1.6} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />)}
      </svg>
    </div>
  );
}
