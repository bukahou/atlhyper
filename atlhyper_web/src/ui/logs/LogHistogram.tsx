"use client";

/**
 * 每个时段的日志条数（按级别叠起来）与总数。数都来自后端：points 按时间一点一行，total 是这个时间窗的总数。
 */
import type { ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { rowTime } from "@/ui/format/time";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function LogHistogram({
  query,
  className = "c12",
  title,
  sub,
  after,
}: {
  query: UseQueryResult<LogHistogramResult>;
  className?: string;
  /** 换掉默认的标题与说明（总览里叫「日志」，说明处放链接） */
  title?: ReactNode;
  sub?: ReactNode;
  /** 图下面再放的东西（总览里的「条数最多的服务」） */
  after?: ReactNode;
}) {
  const { t } = useI18n();
  const s = t.ui.logs;
  const total = query.data?.total;
  const until = query.data?.window?.to;
  const layers = [
    { key: "error", label: s.levels.error, color: "var(--crit)" },
    { key: "warn", label: s.levels.warn, color: "var(--warn)" },
    { key: "info", label: s.levels.info, color: "var(--series)" },
    { key: "other", label: s.levels.other, color: "var(--fg4)" },
  ];
  return (
    <section className={`card cc ${className}`}>
      <div className="cc-hd">
        <div>
          <b>{title ?? s.chart.title}</b>
          <span>{sub ?? (until ? fill(s.chart.subUntil, { to: rowTime(until, false) }) : s.chart.sub)}</span>
        </div>
        <div className="row">
          <div className="legend">
            <span><i className="crit" />{s.levels.error}</span>
            <span><i className="warn" />{s.levels.warn}</span>
            <span><i className="s1" />{s.levels.info}</span>
            <span><i />{s.levels.other}</span>
          </div>
          {total !== undefined && (
            <strong>
              {grouped(total)}
              <small>{s.chart.unit}</small>
            </strong>
          )}
        </div>
      </div>
      <QueryBlock signal="logs" query={query} requireCluster>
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
      {after}
    </section>
  );
}
