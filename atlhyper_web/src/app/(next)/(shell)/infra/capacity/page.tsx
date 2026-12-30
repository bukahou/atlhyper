"use client";

/**
 * 基础设施 · 容量：先一句话说哪个最先不够、大约什么时候，再是那一项的预测图与多久会用完、贴着上限的容器（没有就不出现）、
 * 申请的和实际用的（有危险的在前，再是省得多的）、从这里生成的方案（没有就不出现）。这些数怎么算的收在「？」里。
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
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { PlanList } from "@/ui/plans/PlanList";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useCrumbs } from "@/ui/shell/crumbs";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/ui/paths";
import { ForecastChartCard } from "./_parts/ForecastChartCard";
import { ForecastsTable } from "./_parts/ForecastsTable";
import { NearLimitCard } from "./_parts/NearLimitCard";
import { RequestedLine } from "./_parts/RequestedLine";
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
      <main className="content wide">
        <InfraTabs on="capacity" />
        <div className="c12 log-head"><h1>{s.title}</h1></div>
        <div className="c12">
          <Locked need="metrics.read" />
        </div>
      </main>
    );
  }
  return (
    <main className="content wide">
      <InfraTabs on="capacity" />
      <div className="c12 log-head">
        <h1>{s.title}</h1>
        {list?.computedAt && <small className="mut2">{fill(s.computedAt, { time: shortDateTime(list.computedAt, now) })}</small>}
        <Hint>
          <p>{s.desc}</p>
          {params && <p>{fill(s.note, { usage: params.usageWindowDays, history: params.historyDays, days: list?.dataDays ?? 0, min: params.minDays, jumpPct: params.jumpMinPct, jumpFactor: params.jumpFactor, throttledPct: params.throttledPct, throttledMinutes: params.throttledMinutes })}</p>}
        </Hint>
      </div>
      <InsightLine query={insight} />
      {noTelemetry && <p className="c12 xs mut2">{s.noTelemetry}</p>}
      <BlockBoundary card="c7">
        <ForecastChartCard item={item} list={forecasts} detail={detail} loading={!ready || forecasts.isPending} />
      </BlockBoundary>
      <Card title={s.forecasts.title} aside={list && list.dataDays > 0 && <span>{fill(s.forecasts.aside, { days: list.dataDays })}</span>} className="c5 cap-eta">
        <QueryBlock query={forecasts} requireCluster>
          {(l) => <ForecastsTable list={l} picked={picked} onPick={setPickedKey} />}
        </QueryBlock>
      </Card>
      {list && <BlockBoundary card="c12"><NearLimitCard data={list.nearLimit} /></BlockBoundary>}
      <Card title={s.rightsizing.title} aside={params && <span>{fill(s.rightsizing.aside, { days: params.usageWindowDays })}</span>} className="c12 cap-size">
        {list && <RequestedLine summary={list.summary} />}
        {/* 实际用量来自采集器抓的 kubelet 统计 */}
        {noTelemetry ? (
          <NoTelemetry />
        ) : (
          <QueryBlock query={rightsizing} requireCluster>
            {(d) => <RightsizingTable data={d} />}
          </QueryBlock>
        )}
      </Card>
      {ready && !can("commands.read") ? (
        <Card title={s.plans.title} aside={<span>{s.plans.aside}</span>} className="c12"><Locked need="commands.read" /></Card>
      ) : (
        rightsizing.data && rightsizing.data.plans.length > 0 && (
          <Card title={s.plans.title} aside={<span>{s.plans.aside}</span>} className="c12"><PlanList plans={rightsizing.data.plans} /></Card>
        )
      )}
    </main>
  );
}
