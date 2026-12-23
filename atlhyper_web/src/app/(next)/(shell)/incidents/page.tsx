"use client";

/**
 * 事件（/incidents）：四个数、最近 7 天每天几起、反复出现的主体、全部事件。
 * 筛选（进行中 / 已结束 / 没人认领 / 等复盘）由后端做，各筛选的个数随列表一起返回。
 * 汇总带设备时区，后端按它切天。
 * 计划内的中断不在这些数和列表里：筛选里单独一项「计划内」，列表上方另有一条写最近一次；选了就只列它们，写在地址里（?planned=1）。
 */
import { useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { deviceTimeZone, shortDateTime } from "@/ui/format/time";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { incidentPageQuery, incidentsOverviewQuery, type IncidentFilter } from "@/queries/aiops";
import { incidentsInsightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { StackedBars } from "@/ui/charts/StackedBars";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { FilterBar } from "@/ui/primitives/FilterBar";
import { Dot } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { IncidentListFooter } from "./_parts/IncidentListFooter";
import { IncidentStats } from "./_parts/IncidentStats";
import { IncidentTable } from "./_parts/IncidentTable";
import { PlannedIncidents } from "./_parts/PlannedIncidents";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

const FILTERS: IncidentFilter[] = ["all", "active", "resolved", "unowned", "postmortem"];
const PAGE = 50;
/** 「计划内」与几种状态并排选，另走一个查询 */
const PLANNED = "planned";

export default function IncidentsPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const overview = useQuery(incidentsOverviewQuery(clusterId, tz));
  const [limit, setLimit] = useState(PAGE);
  const [filter, setFilter] = useState<IncidentFilter>("all");
  const router = useRouter();
  const onlyPlanned = useSearchParams().get("planned") === "1";
  const list = useQuery(onlyPlanned ? incidentPageQuery(clusterId, limit, "all", "only") : incidentPageQuery(clusterId, limit, filter));
  const insight = useQuery(incidentsInsightQuery(clusterId, tz));
  const shown = list.data?.incidents ?? [];
  const total = list.data?.total ?? 0;
  const counts = list.data?.counts;
  const count: Record<IncidentFilter, number | undefined> = {
    all: counts?.all, active: counts?.active, resolved: counts?.resolved, unowned: counts?.unowned, postmortem: counts?.postmortemPending,
  };
  const label: Record<IncidentFilter, string> = { all: s.filters.all, active: s.filters.active, resolved: s.filters.recovered, unowned: s.filters.unowned, postmortem: s.filters.postmortem };
  const planned = counts?.expected ?? 0;
  const showPlanned = (on: boolean) => {
    setLimit(PAGE);
    if (on !== onlyPlanned) router.replace(paths.incidents({ planned: on }), { scroll: false });
  };
  const pick = (f: IncidentFilter) => {
    setFilter(f);
    showPlanned(false);
  };
  const d = overview.data;
  // 每天的 critical 一栏数的是 severeFrom 及以上（后端给），图例按它写
  const sev = d ? (s.severity[d.severeFrom] ?? d.severeFrom) : "";
  const legendCritical = fill(s.daily.critical, { sev });
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      <InsightLine query={insight} />
      <BlockBoundary card="c12"><IncidentStats data={d} error={overview.error} /></BlockBoundary>
      <UnverifiedPlans clusterId={clusterId} />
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
                  { key: "warning", label: s.daily.warning, color: "var(--warn)" },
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
                <b>{r.name}</b>
                <span>{[r.type && (s.subjectType[r.type] ?? r.type), r.namespace, fill(s.recurring.times, { n: r.count })].filter(Boolean).join(" · ")}</span>
              </div>
            ))
          }
        </QueryBlock>
      </Card>
      <FilterBar
        groups={[
          {
            key: "state",
            label: t.ui.states.statusLabel,
            value: onlyPlanned ? PLANNED : filter,
            options: [...FILTERS.map((f) => ({ value: f, label: label[f], count: count[f] })), ...(planned > 0 || onlyPlanned ? [{ value: PLANNED, label: t.ui.expected.tag, count: planned }] : [])],
            onChange: (v) => (v === PLANNED ? showPlanned(true) : pick(v as IncidentFilter)),
          },
        ]}
      />
      <Card title={onlyPlanned ? t.ui.expected.list.title : s.table.title} aside={<span>{onlyPlanned ? t.ui.expected.list.sorted : s.table.hint}</span>} className="c12">
        {planned > 0 && <PlannedIncidents clusterId={clusterId} count={planned} page={PAGE} showing={onlyPlanned} onToggle={() => showPlanned(!onlyPlanned)} />}
        <QueryBlock query={list} requireCluster isEmpty={() => shown.length === 0} empty={onlyPlanned ? t.ui.expected.list.empty : s.table.empty} onClearFilters={!onlyPlanned && filter !== "all" ? () => pick("all") : undefined}>
          {() => <IncidentTable incidents={shown} label={onlyPlanned ? t.ui.expected.list.title : s.table.title} />}
        </QueryBlock>
        {list.data && <IncidentListFooter shown={shown.length} total={total} page={PAGE} busy={list.isFetching} onMore={() => setLimit((n) => n + PAGE)} />}
      </Card>
    </main>
  );
}
