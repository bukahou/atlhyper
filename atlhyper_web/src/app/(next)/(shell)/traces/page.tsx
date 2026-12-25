"use client";

/**
 * 链路列表（/traces）：按服务与耗时筛、顶上四个数（0 级可看）、每条请求的散点与请求清单（要 traces.read，慢的在前）。
 * 时间范围跟顶栏；地址里带了 ?from=&to= 时只看那一段（不跟顶栏，见 usePageRange）。不选服务时后端取请求最多的那个。
 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { insightQuery } from "@/queries/insight";
import { apmCorrelationsQuery, apmTracesQuery, tracesOverviewQuery } from "@/queries/observe-apm";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Scatter } from "@/ui/charts/Scatter";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { uiRangeParams, uiRangeWindow } from "@/ui/hooks/useUiRange";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { useNow } from "@/ui/hooks/useNow";
import { crossesDays } from "@/ui/format/time";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { FilterBar, useEnvFilter } from "@/ui/primitives/FilterBar";
import { Card, Empty, PageHeader } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { TraceCompare } from "./_parts/TraceCompare";
import { TraceStats } from "./_parts/TraceStats";
import { useInitialParam } from "@/ui/hooks/useInitialParam";
import { TraceTable } from "@/ui/traces/TraceTable";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { LoadFailed } from "@/ui/states/LoadFailed";

const DURATIONS = ["", "100", "500", "1000"] as const;
/** 散点与清单最多取几条（按耗时倒序，取满时散点上写明只画了最慢的这些） */
const SLOWEST = 200;

export default function TracesPage() {
  const { t } = useI18n();
  const s = t.ui.traces;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const { range, fixed } = usePageRange();
  const params = uiRangeParams(range);
  const nowMs = useNow(60_000).getTime();
  const withDate = crossesDays(...uiRangeWindow(range, nowMs));
  const [picked, setPicked] = useState("");
  // 从服务详情点「看链路」过来时（?service=）先选中那个服务
  useInitialParam("service", setPicked);
  // 同名的服务不止一个时，地址里还带着命名空间与环境；换服务就不再按它筛
  const [namespace, setNamespace] = useState("");
  useInitialParam("namespace", setNamespace);
  const [minMs, setMinMs] = useState<(typeof DURATIONS)[number]>("");
  // 环境：null = 全部环境，空串 = 未标环境；选项由后端随汇总给，两个以上时才出现
  const [env, setEnv] = useState<string | null>(null);
  useInitialParam("env", setEnv);
  const envFilter = env !== null ? { env } : {};
  const scope = { ...envFilter, ...(picked && namespace ? { namespace } : {}) };
  const overview = useQuery(tracesOverviewQuery(clusterId, picked, env, params));
  const service = picked || overview.data?.service || "";
  const insight = useQuery(insightQuery("traces", clusterId, picked, true, params, envFilter));
  const traces = useQuery(apmTracesQuery(clusterId, { service, ...scope, sort: "duration_desc", limit: SLOWEST, ...(minMs ? { minDurationMs: Number(minMs) } : {}) }, params, ready && can("traces.read") && service !== ""));
  const compare = useQuery(apmCorrelationsQuery(clusterId, { serviceName: service, ...scope, correlationMode: "latency" }, params, ready && can("traces.read") && service !== ""));
  const envFilterGroup = useEnvFilter(overview.data?.environments ?? [], env, (v) => {
    setEnv(v);
    setPicked("");
  });
  // 这段时间没有带链路的服务：下面几块的查询都不发，直接显示空状态（否则一直停在加载）
  const noService = overview.data !== undefined && service === "";
  // 汇总没取到、又没指定服务：不知道看哪个服务，下面几块跟着写没取到（否则一直停在加载）
  const blocked = overview.isError && service === "";
  const units = t.ui.services.units;
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.traces(picked ? { name: picked, namespace: namespace || undefined, env } : undefined)} />}
      <InsightLine query={insight} />
      <FilterBar
        groups={[
          // 总要选中一个服务：没有「不筛」这一项
          { key: "service", label: s.filters.service, value: service, options: (overview.data?.services ?? (service ? [service] : [])).map((name) => ({ value: name, label: name })), onChange: setPicked, as: "select" },
          envFilterGroup,
          { key: "duration", label: s.filters.duration, value: minMs, options: DURATIONS.map((d) => ({ value: d, label: d ? s.filters.over[d] : s.filters.any })), onChange: (v) => setMinMs(v as (typeof DURATIONS)[number]) },
        ]}
      />
      {overview.isError && !overview.data ? (
        <Card className="c12">
          <QueryBlock query={overview} range={range} requireCluster>{() => null}</QueryBlock>
        </Card>
      ) : overview.data && overview.data.service === "" ? (
        <Card className="c12">
          <Empty>{s.overviewEmpty}</Empty>
        </Card>
      ) : (
        <BlockBoundary card="c12"><TraceStats query={overview} /></BlockBoundary>
      )}
      {minMs && <p className="c12 sm mut2">{fill(s.filters.scope, { over: s.filters.over[minMs] })}</p>}
      {!can("traces.read") ? (
        <div className="c12">
          <Locked need="traces.read" />
        </div>
      ) : (
        <>
          <section className="card cc c7">
            <div className="cc-hd">
              <div>
                <b>{s.scatter.title}</b>
                <span>{traces.data && traces.data.traces.length >= SLOWEST ? fill(s.scatter.subSlowest, { count: traces.data.traces.length }) : s.scatter.sub}</span>
              </div>
              <div className="legend">
                <span><i className="s1" />{s.scatter.ok}</span>
                <span><i className="crit" />{s.scatter.error}</span>
              </div>
            </div>
            {noService ? <Empty>{s.list.empty}</Empty> : blocked ? <LoadFailed query={overview} /> : <QueryBlock signal="traces" query={traces} range={range} requireCluster>
              {(d) => (
                <Scatter
                  points={d.traces.map((x) => ({ key: x.traceId, t: Date.parse(x.timestamp), v: x.durationMs, bad: x.hasError }))}
                  label={s.scatter.title}
                  empty={s.list.empty}
                  format={(v) => msText(v, units)}
                  onPick={(id) => router.push(paths.trace(id))}
                />
              )}
            </QueryBlock>}
          </section>
          <TraceCompare query={compare} noService={noService} blockedBy={blocked ? overview : undefined} />
          <Card title={s.list.title} aside={<span>{s.list.hint}</span>} className="c12">
            {noService ? <Empty>{s.list.empty}</Empty> : blocked ? <LoadFailed query={overview} /> : <QueryBlock signal="traces" query={traces} range={range} requireCluster isEmpty={(d) => d.traces.length === 0} empty={s.list.empty} onClearFilters={minMs ? () => setMinMs("") : undefined}>
              {(d) => <TraceTable traces={d.traces} withDate={withDate} />}
            </QueryBlock>}
          </Card>
        </>
      )}
    </main>
  );
}
