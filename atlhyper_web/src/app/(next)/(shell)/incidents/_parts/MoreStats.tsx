"use client";

/**
 * 收起的「更多统计」：平台那句提示、四个数、最近 7 天每天几件、反复出事的对象。点开才取平台那句提示。
 * 汇总带设备时区，后端按它切天
 */
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { useState } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { IncidentsOverview } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { incidentsInsightQuery } from "@/queries/insight";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Dot } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { IncidentStats } from "./IncidentStats";

export function MoreStats({ clusterId, tz, overview }: { clusterId: string; tz: string; overview: UseQueryResult<IncidentsOverview> }) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  const [open, setOpen] = useState(false);
  return (
    <details className="g-more c12" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {c.stats} <small>{c.statsHint}</small>
      </summary>
      {open && <Stats clusterId={clusterId} tz={tz} overview={overview} />}
    </details>
  );
}

function Stats({ clusterId, tz, overview }: { clusterId: string; tz: string; overview: UseQueryResult<IncidentsOverview> }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const insight = useQuery(incidentsInsightQuery(clusterId, tz));
  const d = overview.data;
  // 每天的 critical 一栏数的是 severeFrom 及以上（后端给），图例按它写
  const legendCritical = fill(s.daily.critical, { sev: d ? (s.severity[d.severeFrom] ?? d.severeFrom) : "" });
  return (
    <div className="g-grid">
      <InsightLine query={insight} />
      <IncidentStats data={d} error={overview.error} />
      <section className="card cc c8">
        <div className="cc-hd">
          <div>
            <b>{s.daily.title}</b>
            <span>{d ? fill(s.daily.subTz, { tz: d.tz }) : s.daily.sub}</span>
          </div>
          <div className="legend">
            <span><i className="warn" />{s.daily.warning}</span>
            <span><i className="crit" />{legendCritical}</span>
          </div>
        </div>
        <QueryBlock query={overview} requireCluster>
          {(o) =>
            o.daily.every((x) => x.warning + x.critical === 0) ? (
              <div className="empty">{o.watchedSince ? fill(s.daily.emptySince, { at: shortDateTime(o.watchedSince, new Date()) }) : s.daily.empty}</div>
            ) : (
              <StackedBars
                points={o.daily.map((x) => ({ warning: x.warning, critical: x.critical }))}
                times={o.daily.map((x) => x.day)}
                layers={[
                  { key: "warning", label: s.daily.warning, color: "var(--warn-fill)" },
                  { key: "critical", label: legendCritical, color: "var(--crit)" },
                ]}
                label={s.daily.title}
                empty={s.daily.empty}
                format={(v) => grouped(v)}
                tickLabel={(day) => day.slice(5)}
              />
            )
          }
        </QueryBlock>
      </section>
      <Card title={s.recurring.title} aside={<span>{s.recurring.sub}</span>} className="c4">
        <QueryBlock query={overview} requireCluster isEmpty={(o) => o.recurring.length === 0} empty={s.recurring.empty}>
          {(o) =>
            o.recurring.map((r) => (
              <div key={r.entityKey} className="inc">
                <Dot tone="warn" />
                <b><ObjectTile kind={r.type} namespace={r.namespace} name={r.name} />{r.name}</b>
                <span>{[r.type && (s.subjectType[r.type] ?? r.type), r.namespace, fill(s.recurring.times, { n: r.count })].filter(Boolean).join(" · ")}</span>
              </div>
            ))
          }
        </QueryBlock>
      </Card>
    </div>
  );
}
