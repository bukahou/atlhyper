"use client";

/**
 * 链路列表（/traces）：按服务与耗时筛、顶上四个数（0 级可看）、每条请求的散点与请求清单（要 traces.read，慢的在前）。
 * 时间范围跟顶栏；地址里带了 ?from=&to= 时只看那一段（不跟顶栏，见 usePageRange）。
 * 没选服务时散点与清单看全部服务、先列有问题的（失败的、比平时慢的，后端判），都没有时列最慢的；
 * 顶上四个数与「差在哪」要落到一个服务上，说的是后端取的请求最多的那个，写明是谁。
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
  const which = picked ? { service: picked, ...scope, sort: "duration_desc" as const } : { ...envFilter, problems: true as const };
  const traces = useQuery(apmTracesQuery(clusterId, { ...which, limit: SLOWEST, ...(minMs ? { minDurationMs: Number(minMs) } : {}) }, params, ready && can("traces.read")));
  const compare = useQuery(apmCorrelationsQuery(clusterId, { serviceName: service, ...scope, correlationMode: "latency" }, params, ready && can("traces.read") && service !== ""));
  const envFilterGroup = useEnvFilter(overview.data?.environments ?? [], env, (v) => {
    setEnv(v);
    setPicked("");
  });
  // 这段时间没有带链路的服务：要落到一个服务上的那几块不查，直接显示空状态（否则一直停在加载）
  const noService = overview.data !== undefined && service === "";
  // 汇总没取到、又没指定服务：不知道「差在哪」看哪个服务，跟着写没取到（否则一直停在加载）
  const blocked = overview.isError && service === "";
  const units = t.ui.services.units;
  const slowestOnly = traces.data?.pick === "slowest";
  const pickHint = traces.data?.pick === "problems" ? s.problems.hint : slowestOnly ? s.problems.none : s.list.hint;
  const dots = traces.data?.traces.length ?? 0;
  const scatterSub = traces.data?.pick === "problems" ? s.problems.sub : dots >= SLOWEST ? fill(s.scatter.subSlowest, { count: dots }) : s.scatter.sub;
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.traces(picked ? { name: picked, namespace: namespace || undefined, env } : undefined)} />}
      <InsightLine query={insight} />
      <FilterBar
        groups={[
          { key: "service", label: s.filters.service, value: picked, options: [{ value: "", label: s.problems.all }, ...(overview.data?.services ?? (picked ? [picked] : [])).map((name) => ({ value: name, label: name }))], onChange: setPicked, as: "select" },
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
      {!picked && service !== "" && <p className="c12 sm mut2">{fill(s.problems.busiest, { service })}</p>}
      {minMs && <p className="c12 sm mut2">{fill(s.filters.scope, { over: s.filters.over[minMs] })}</p>}
      {!can("traces.read") ? (
        <div className="c12">
          <Locked need="traces.read" />
        </div>
      ) : (
        <>
          <section className="card cc c7 cc-fill">
            <div className="cc-hd">
              <div>
                <b>{s.scatter.title}</b>
                <span>{scatterSub}</span>
              </div>
              <div className="legend">
                <span><i className="s1" />{s.scatter.ok}</span>
                <span><i className="crit" />{s.scatter.error}</span>
              </div>
            </div>
            <QueryBlock signal="traces" query={traces} range={range} requireCluster>
              {(d) => (
                <Scatter
                  points={d.traces.map((x) => ({ key: x.traceId, t: Date.parse(x.timestamp), v: x.durationMs, bad: x.hasError && x.errorClass !== "client" }))}
                  label={s.scatter.title}
                  empty={s.list.empty}
                  format={(v) => msText(v, units)}
                  onPick={(id) => router.push(paths.trace(id))}
                />
              )}
            </QueryBlock>
          </section>
          <TraceCompare query={compare} noService={noService} blockedBy={blocked ? overview : undefined} />
          <Card title={s.list.title} aside={<span>{pickHint}</span>} className="c12">
            <QueryBlock signal="traces" query={traces} range={range} requireCluster isEmpty={(d) => d.traces.length === 0} empty={s.list.empty} onClearFilters={minMs ? () => setMinMs("") : undefined}>
              {(d) => <TraceTable traces={d.traces} withDate={withDate} showService={!picked} />}
            </QueryBlock>
          </Card>
        </>
      )}
    </main>
  );
}
