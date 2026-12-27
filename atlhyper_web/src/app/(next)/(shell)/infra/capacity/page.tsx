"use client";

/**
 * 基础设施 · 容量：结论、顶上四个数、选中那一项的预测图、多久会用完、申请的和实际用的、从这里生成的方案、这些数怎么算的。
 * 结果由后端几小时算一次（页面只读）。这是真实数据页：要 metrics.read（0 级就有），没有时显示锁；附带的方案另要 commands.read。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useCan } from "@/hooks/useCan";
import { capacityForecastQuery, capacityForecastsQuery, capacityRightsizingQuery } from "@/queries/capacity";
import { insightQuery } from "@/queries/insight";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { PlanList } from "@/ui/plans/PlanList";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useCrumbs } from "@/ui/shell/crumbs";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/ui/paths";
import { CapacityStats } from "./_parts/CapacityStats";
import { ForecastChartCard } from "./_parts/ForecastChartCard";
import { ForecastsTable } from "./_parts/ForecastsTable";
import { NearLimitTable } from "./_parts/NearLimitTable";
import { RightsizingTable } from "./_parts/RightsizingTable";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

export default function CapacityPage() {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const infra = t.ui.infra;
  useCrumbs([{ label: infra.crumb, href: paths.infra() }, { label: s.crumb }]);
  const ready = useSessionReady();
  const can = useCan();
  const real = ready && can("metrics.read");
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const forecasts = useQuery(capacityForecastsQuery(clusterId, real));
  const rightsizing = useQuery(capacityRightsizingQuery(clusterId, real));
  const insight = useQuery(insightQuery("capacity", clusterId, "", real));
  const noTelemetry = useNoTelemetry();
  const [pickedKey, setPickedKey] = useState("");

  const list = forecasts.data;
  // 默认看最先用完的那一项；点表里的一行换
  const picked = pickedKey || list?.summary.first?.key || list?.items[0]?.key || "";
  const detail = useQuery(capacityForecastQuery(clusterId, picked, real));
  const item = list?.items.find((it) => it.key === picked);
  const params = list?.params;

  if (ready && !real) {
    return (
      <main className="content">
        <InfraTabs on="capacity" />
        <PageHeader className="c12" title={s.title} desc={s.desc} />
        <div className="c12">
          <Locked need="metrics.read" />
        </div>
      </main>
    );
  }
  return (
    <main className="content">
      <InfraTabs on="capacity" />
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      <InsightLine query={insight} />
      {noTelemetry && <p className="c12 xs mut2">{s.noTelemetry}</p>}
      <BlockBoundary card="c12"><CapacityStats list={list} error={forecasts.error} /></BlockBoundary>
      <BlockBoundary card="c7">
        <ForecastChartCard item={item} list={forecasts} detail={detail} loading={!ready || forecasts.isPending} />
      </BlockBoundary>
      <Card title={s.forecasts.title} aside={list && list.dataDays > 0 && <span>{fill(s.forecasts.aside, { days: list.dataDays })}</span>} className="c5">
        <QueryBlock query={forecasts} requireCluster>
          {(l) => <ForecastsTable list={l} picked={picked} onPick={setPickedKey} />}
        </QueryBlock>
      </Card>
      <Card title={s.nearLimit.title} aside={list && <span>{fill(s.nearLimit.aside, { percent: list.nearLimit.percent, hours: list.nearLimit.hours })}</span>} className="c12">
        <QueryBlock query={forecasts} requireCluster>
          {(l) => <NearLimitTable data={l.nearLimit} />}
        </QueryBlock>
      </Card>
      <Card title={s.rightsizing.title} aside={params && <span>{fill(s.rightsizing.aside, { days: params.usageWindowDays })}</span>} className="c12">
        {/* 实际用量来自采集器抓的 kubelet 统计 */}
        {noTelemetry ? (
          <NoTelemetry />
        ) : (
          <QueryBlock query={rightsizing} requireCluster>
            {(d) => <RightsizingTable data={d} />}
          </QueryBlock>
        )}
      </Card>
      <Card title={s.plans.title} aside={<span>{s.plans.aside}</span>} className="c12">
        {ready && !can("commands.read") ? (
          <Locked need="commands.read" />
        ) : (
          <QueryBlock query={rightsizing} requireCluster isEmpty={(d) => d.plans.length === 0} empty={s.plans.none}>
            {(d) => <PlanList plans={d.plans} />}
          </QueryBlock>
        )}
      </Card>
      {params && (
        <p className="c12 xs mut2">
          {fill(s.note, { usage: params.usageWindowDays, history: params.historyDays, days: list?.dataDays ?? 0, min: params.minDays, jumpPct: params.jumpMinPct, jumpFactor: params.jumpFactor, throttledPct: params.throttledPct, throttledMinutes: params.throttledMinutes })}
          {list?.computedAt && ` ${fill(s.computedAt, { time: shortDateTime(list.computedAt, now) })}`}
        </p>
      )}
    </main>
  );
}
