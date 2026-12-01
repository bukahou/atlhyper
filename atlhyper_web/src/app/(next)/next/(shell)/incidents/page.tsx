"use client";

/**
 * 事件（/next/incidents）：四个数、最近 7 天每天几起、反复出现的主体、全部事件（进行中 / 已恢复对已加载的列表即时筛）。
 * 汇总带设备时区，后端按它切天。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { incidentPageQuery, incidentsOverviewQuery } from "@/queries/aiops";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { isActive } from "@/ui/incidents/format";
import { Btn, Chip, Dot } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { IncidentStats } from "./_parts/IncidentStats";
import { IncidentTable } from "./_parts/IncidentTable";

type Filter = "all" | "active" | "recovered";
const PAGE = 50;
const deviceTz = () => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
};

export default function IncidentsPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTz);
  const overview = useQuery(incidentsOverviewQuery(clusterId, tz));
  const [limit, setLimit] = useState(PAGE);
  const list = useQuery(incidentPageQuery(clusterId, limit));
  const insight = useQuery(insightQuery("incidents", clusterId));
  const [filter, setFilter] = useState<Filter>("all");
  const all = list.data?.incidents ?? [];
  const total = list.data?.total ?? 0;
  // 筹码上的数用后端的：总数来自列表接口，进行中来自汇总；已加载的那几页只用来即时筛
  const active = overview.data?.active ?? 0;
  const shown = filter === "all" ? all : all.filter((x) => (filter === "active") === isActive(x.state));
  const d = overview.data;
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={s.title}
        desc={s.desc}
        actions={
          <span className="row wrap">
            <Chip on={filter === "all"} onClick={() => setFilter("all")}>{s.filters.all} <b>{total}</b></Chip>
            <Chip on={filter === "active"} onClick={() => setFilter("active")}>{s.filters.active} <b>{active}</b></Chip>
            <Chip on={filter === "recovered"} onClick={() => setFilter("recovered")}>{s.filters.recovered} <b>{Math.max(0, total - active)}</b></Chip>
          </span>
        }
      />
      <InsightLine query={insight} />
      <IncidentStats data={d} />
      <section className="card cc c8">
        <div className="cc-hd">
          <div>
            <b>{s.daily.title}</b>
            <span>{s.daily.sub}</span>
          </div>
          <div className="legend">
            <span><i className="warn" />{s.daily.warning}</span>
            <span><i className="crit" />{s.daily.critical}</span>
          </div>
        </div>
        <QueryBlock query={overview} requireCluster>
          {(o) =>
            o.daily.every((x) => x.warning + x.critical === 0) ? (
              <div className="empty">{s.daily.empty}</div>
            ) : (
              <StackedBars
                points={o.daily.map((x) => ({ warning: x.warning, critical: x.critical }))}
                times={o.daily.map((x) => x.day)}
                layers={[
                  { key: "warning", label: s.daily.warning, color: "var(--warn)" },
                  { key: "critical", label: s.daily.critical, color: "var(--crit)" },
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
                <b>{r.name}</b>
                <span>{fill(s.recurring.times, { n: r.count })}</span>
              </div>
            ))
          }
        </QueryBlock>
      </Card>
      <Card title={s.table.title} aside={<span>{s.table.hint}</span>} className="c12">
        <QueryBlock query={list} requireCluster isEmpty={() => shown.length === 0} empty={s.table.empty}>
          {() => <IncidentTable incidents={shown} />}
        </QueryBlock>
        <div className="card-ft">
          <span>{fill(s.table.loaded, { n: all.length, total })}</span>
          {all.length < total && (
            <Btn small onClick={() => setLimit((n) => n + PAGE)} disabled={list.isFetching}>
              {fill(s.table.more, { n: Math.min(PAGE, total - all.length) })}
            </Btn>
          )}
        </div>
      </Card>
    </main>
  );
}
