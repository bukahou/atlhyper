"use client";

/**
 * 事件（/incidents）：现在有几件没好、最近 7 天一行数、筛选、逐件列出（什么时候、出了什么事、为什么、坏了多久、多严重）。
 * 筛选由后端做，个数随列表一起返回；计划内的中断同一个来源收成一行，选「计划内」才逐件列，写在地址里（?planned=1）。
 * 每天几件的图、反复出事的对象收在「更多统计」里
 */
import { useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { incidentPageQuery, incidentsOverviewQuery } from "@/queries/aiops";
import { useNow } from "@/ui/hooks/useNow";
import { fill } from "@/ui/format/template";
import { deviceTimeZone, shortDateTime } from "@/ui/format/time";
import { durationLabel } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { NeedText } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { IncidentFilters, PLANNED, type ListFilter } from "./_parts/IncidentFilters";
import { IncidentList } from "./_parts/IncidentList";
import { IncidentListFooter } from "./_parts/IncidentListFooter";
import { IncidentSummary } from "./_parts/IncidentSummary";
import { MoreStats } from "./_parts/MoreStats";

const PAGE = 50;

export default function IncidentsPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const c = t.ui.incidentList;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const now = useNow(60_000);
  const overview = useQuery(incidentsOverviewQuery(clusterId, tz));
  const [limit, setLimit] = useState(PAGE);
  const [picked, setPicked] = useState<Exclude<ListFilter, typeof PLANNED>>("all");
  const router = useRouter();
  const onlyPlanned = useSearchParams().get("planned") === "1";
  const list = useQuery(onlyPlanned ? incidentPageQuery(clusterId, limit, "all", "only") : incidentPageQuery(clusterId, limit, picked));
  const filter: ListFilter = onlyPlanned ? PLANNED : picked;
  const pick = (f: ListFilter) => {
    setLimit(PAGE);
    if (f !== PLANNED) setPicked(f);
    if ((f === PLANNED) !== onlyPlanned) router.replace(paths.incidents({ planned: f === PLANNED }), { scroll: false });
  };
  const x = list.data;
  const shown = x?.incidents ?? [];
  const planned = filter === "all" && x && shown.length >= x.total ? { rows: x.plannedRepeats, days: x.repeatedDays, onOpen: () => pick(PLANNED) } : undefined;
  const repeatedRule = fill(c.repeatedHint, { days: x?.repeatedDays ?? 30, n: x?.repeatedMin ?? 3, again: x?.repeatedAgainDays ?? 7 });
  const d = overview.data;
  const quiet = d?.lastResolvedAt ? durationLabel((now.getTime() - Date.parse(d.lastResolvedAt)) / 1000, s.duration) : "";
  const head = !d ? undefined : d.watchedSince && d.last7d === 0 && d.active === 0 ? fill(s.daily.emptySince, { at: shortDateTime(d.watchedSince, now) }) : d.active > 0 ? fill(c.live, { n: d.active }) : quiet ? fill(c.calm, { d: quiet }) : c.calmPlain;
  const title = onlyPlanned ? t.ui.expected.list.title : s.table.title;
  return (
    <main className="content wide">
      <PageHeader className="c12" title={s.title} desc={head} />
      <BlockBoundary card="c12">{overview.isError && !d ? <div className="c12"><LoadFailed query={overview} line /></div> : <IncidentSummary data={d} />}</BlockBoundary>
      <UnverifiedPlans clusterId={clusterId} />
      <IncidentFilters value={filter} counts={x?.counts} repeatedRule={repeatedRule} onPick={pick} />
      {x?.causesHidden && shown.length > 0 && <p className="g-hidden c12"><NeedText need="ai.analyze" text={c.hidden} /></p>}
      <Card className="c12">
        <QueryBlock query={list} requireCluster isEmpty={() => shown.length === 0 && !planned?.rows.length} empty={onlyPlanned ? t.ui.expected.list.empty : s.table.empty} onClearFilters={filter !== "all" ? () => pick("all") : undefined}>
          {() => <IncidentList incidents={shown} repeatedDays={x?.repeatedDays ?? 30} label={title} causesHidden={x?.causesHidden ?? false} planned={planned} />}
        </QueryBlock>
        {x && <IncidentListFooter objects={filter === "repeated" ? repeatedRule : undefined} shown={shown.length} total={x.total} page={PAGE} busy={list.isFetching} onMore={() => setLimit((n) => n + PAGE)} />}
      </Card>
      <MoreStats clusterId={clusterId} tz={tz} overview={overview} />
    </main>
  );
}
