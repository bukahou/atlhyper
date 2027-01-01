"use client";

/** 每个时段的条数，按级别叠起来的那张柱图，与它的图例。集群里的日志、外面机器的日志用同一张 */
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/lib/format/number";

export function LogLegend() {
  const s = useI18n().t.ui.logs;
  return (
    <div className="legend">
      <span><i className="crit" />{s.levels.error}</span>
      <span><i className="warn" />{s.levels.warn}</span>
      <span><i className="s1" />{s.levels.info}</span>
      <span><i />{s.levels.other}</span>
    </div>
  );
}

export function LogBars({ points }: { points: NonNullable<LogHistogramResult["points"]> }) {
  const s = useI18n().t.ui.logs;
  return (
    <StackedBars
      points={points.map((p) => ({ error: p.error, warn: p.warn, info: p.info, other: p.other }))}
      times={points.map((p) => p.timestamp)}
      layers={[
        { key: "error", label: s.levels.error, color: "var(--crit)" },
        { key: "warn", label: s.levels.warn, color: "var(--warn-fill)" },
        { key: "info", label: s.levels.info, color: "var(--series)" },
        { key: "other", label: s.levels.other, color: "var(--fg4)" },
      ]}
      label={s.chart.title}
      empty={s.chart.empty}
      format={(v) => grouped(v)}
    />
  );
}
