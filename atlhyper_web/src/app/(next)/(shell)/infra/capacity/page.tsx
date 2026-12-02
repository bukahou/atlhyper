"use client";

/**
 * 基础设施 · 容量：结论、顶上四个数、选中那一项的预测图、多久会用完、申请的和实际用的、从这里生成的方案、这些数怎么算的。
 * 结果由后端几小时算一次（页面只读）；要 metrics.read，没有时整页演示数据 + 横幅。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useCan } from "@/hooks/useCan";
import { MOCK_CAPACITY_DETAIL, MOCK_CAPACITY_FORECASTS, MOCK_CAPACITY_RIGHTSIZING } from "@/mock/capacity";
import { capacityForecastQuery, capacityForecastsQuery, capacityRightsizingQuery } from "@/queries/capacity";
import { insightQuery } from "@/queries/insight";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Icon } from "@/ui/primitives/icons";
import { UiLink } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { PlanList } from "@/ui/plans/PlanList";
import { useSettingsMode } from "@/ui/settings/SettingsFrame";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/ui/paths";
import { CapacityStats } from "./_parts/CapacityStats";
import { ForecastChartCard } from "./_parts/ForecastChartCard";
import { ForecastsTable } from "./_parts/ForecastsTable";
import { RightsizingTable } from "./_parts/RightsizingTable";

export default function CapacityPage() {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const infra = t.ui.infra;
  useCrumbs([{ label: infra.crumb, href: paths.infra() }, { label: s.crumb }]);
  const mode = useSettingsMode("metrics.read");
  const real = mode === "real";
  const can = useCan();
  const loginHref = useLoginHref();
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const forecasts = useQuery(capacityForecastsQuery(clusterId, real));
  const rightsizing = useQuery(capacityRightsizingQuery(clusterId, real));
  const insight = useQuery(insightQuery("capacity", clusterId, "", real));
  const [pickedKey, setPickedKey] = useState("");

  const list = real ? forecasts.data : mode === "demo" ? MOCK_CAPACITY_FORECASTS : undefined;
  // 默认看最先用完的那一项；点表里的一行换
  const picked = pickedKey || list?.summary.first?.key || list?.items[0]?.key || "";
  const detail = useQuery(capacityForecastQuery(clusterId, picked, real));
  const item = list?.items.find((it) => it.key === picked);
  const params = list?.params;

  return (
    <>
      {mode === "demo" && (
        <div className="banner">
          <Icon name="alert" />
          <span>{t.ui.states.demoBanner}</span>
          <UiLink href={loginHref}>{t.ui.common.login}</UiLink>
        </div>
      )}
      <main className="content">
        <PageHeader className="c12" title={infra.title} desc={infra.desc} />
        {real && <InsightLine query={insight} />}
        <InfraTabs on="capacity" />
        <CapacityStats list={list} failed={real && forecasts.isError} />
        <ForecastChartCard item={item} detail={real ? detail.data : MOCK_CAPACITY_DETAIL} loading={mode === "loading" || (real && forecasts.isPending)} pending={real && picked !== "" && detail.isPending} failed={real && forecasts.isError && !forecasts.data} detailFailed={real && detail.isError} />
        <Card title={s.forecasts.title} aside={params && <span>{fill(s.forecasts.aside, { days: params.historyDays })}</span>} className="c5">
          {real ? (
            <QueryBlock query={forecasts} requireCluster>
              {(l) => <ForecastsTable list={l} picked={picked} onPick={setPickedKey} />}
            </QueryBlock>
          ) : (
            list && <ForecastsTable list={list} picked={picked} />
          )}
        </Card>
        <Card title={s.rightsizing.title} aside={params && <span>{fill(s.rightsizing.aside, { days: params.usageWindowDays })}</span>} className="c12">
          {real ? (
            <QueryBlock query={rightsizing} requireCluster>
              {(d) => <RightsizingTable data={d} real />}
            </QueryBlock>
          ) : (
            mode === "demo" && <RightsizingTable data={MOCK_CAPACITY_RIGHTSIZING} real={false} />
          )}
        </Card>
        <Card title={s.plans.title} aside={<span>{s.plans.aside}</span>} className="c12">
          {real && !can("commands.read") ? (
            <Locked need="commands.read" />
          ) : real ? (
            <QueryBlock query={rightsizing} requireCluster isEmpty={(d) => d.plans.length === 0} empty={s.plans.none}>
              {(d) => <PlanList plans={d.plans} />}
            </QueryBlock>
          ) : (
            <div className="empty">{s.plans.none}</div>
          )}
        </Card>
        {params && (
          <p className="c12 xs mut2">
            {fill(s.note, { usage: params.usageWindowDays, history: params.historyDays, min: params.minDays })}
            {list?.computedAt && ` ${fill(s.computedAt, { time: shortDateTime(list.computedAt, now) })}`}
          </p>
        )}
      </main>
    </>
  );
}
