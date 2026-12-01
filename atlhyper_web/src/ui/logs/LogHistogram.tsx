"use client";

/**
 * 每个时段的日志条数（按级别叠起来）与总数。数都来自后端：points 按时间一点一行，total 是这个时间窗的总数。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/ui/format/number";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function LogHistogram({ query }: { query: UseQueryResult<LogHistogramResult> }) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const total = query.data?.total;
  const layers = [
    { key: "error", label: s.levels.error, color: "var(--crit)" },
    { key: "warn", label: s.levels.warn, color: "var(--warn)" },
    { key: "info", label: s.levels.info, color: "var(--series)" },
    { key: "other", label: s.levels.other, color: "var(--fg4)" },
  ];
  return (
    <section className="card cc c12">
      <div className="cc-hd">
        <div>
          <b>{s.chart.title}</b>
          <span>{s.chart.sub}</span>
        </div>
        <div className="row">
          <div className="legend">
            <span><i className="crit" />{s.levels.error}</span>
            <span><i className="warn" />{s.levels.warn}</span>
            <span><i className="s1" />{s.levels.info}</span>
          </div>
          {total !== undefined && (
            <strong>
              {grouped(total)}
              <small>{s.chart.unit}</small>
            </strong>
          )}
        </div>
      </div>
      <QueryBlock query={query} requireCluster>
        {(d) =>
          d.points === undefined ? (
            <div className="empty">{s.chart.oldAgent}</div>
          ) : (
            <StackedBars
              points={d.points.map((p) => ({ error: p.error, warn: p.warn, info: p.info, other: p.other }))}
              times={d.points.map((p) => p.timestamp)}
              layers={layers}
              label={s.chart.title}
              empty={s.chart.empty}
              format={(v) => grouped(v)}
            />
          )
        }
      </QueryBlock>
    </section>
  );
}
