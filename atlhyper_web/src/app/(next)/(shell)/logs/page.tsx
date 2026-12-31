"use client";

/**
 * 日志（/logs）：搜索在最上面，级别的条数就是筛选，一条细柱图（拖一段只看那一段），左边按服务、来源筛，日志正文（要 logs.read）从第一屏就开始。
 * 出现最多的错误只有一行，没有错误时不出现。
 * 时间范围跟顶栏；地址里带了 ?from=&to= 时只看那一段（不跟顶栏，见 usePageRange）：列表不刷新，展开与往前翻都在这一段里，没有暂停。
 * 筛选只在后端做（后端一次只接受一个级别、一个服务）。
 * 列表实时刷新；展开一行或往前翻时暂停：时间窗固定成后端给的这一页的起止，往前翻的页都在同一段时间里，集群、筛选或时间范围一变就回到实时
 * （暂停与「加载更早的」都丢掉，再回到原来的条件也是实时）。
 * 选了服务时对照它的 P95：与日志同一个命名空间与环境（没选 = 不分命名空间 / 全部环境）。
 * 换了条件、新结果还没回来时点暂停，不固定上一组条件留着的占位结果：停在这组条件的第一份结果上、回来之前显示加载中（见 ui/logs/log-pause.ts）。
 */
import { useEffect, useRef, useState } from "react";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter, useSearchParams } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { logHistogramQuery, logPagesQuery } from "@/queries/observe-logs";
import { uiRangeParams, uiRangeWindow } from "@/ui/hooks/useUiRange";
import { useNow } from "@/ui/hooks/useNow";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { crossesDays } from "@/ui/format/time";
import { paths } from "@/ui/paths";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { Chip } from "@/ui/primitives/basic";
import { useCrumbs } from "@/ui/shell/crumbs";
import { LEVEL_PARAM, LogFacets, type LogSource } from "./_parts/LogFacets";
import { LogLevels, LogSearch } from "./_parts/LogFilters";
import { LogStrip } from "@/ui/logs/LogStrip";
import { apmServiceSeriesQuery } from "@/queries/observe-apm";
import { Sparkline } from "@/ui/charts/Sparkline";
import { fill } from "@/ui/format/template";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { useInitialParam } from "@/ui/hooks/useInitialParam";
import { notFetched } from "@/lib/view-error";
import { LogList } from "./_parts/LogList";
import { MachineLogs } from "./_parts/MachineLogs";
import { TopErrors } from "./_parts/TopErrors";
import { activePin, keptPin, listSpan, logListView, moreAfterPinStep, pauseStep, pinScope, type LogPin, type PauseStep } from "@/ui/logs/log-pause";
import { useLockText } from "@/ui/hooks/useLockText";

const PAGE = 50;

/** 地址里带着 ?machine= 的看那台外面的机器的，别的看集群里应用的 */
export default function LogsPage() {
  const machine = useSearchParams().get("machine") ?? "";
  return machine ? <MachineLogs key={machine} name={machine} /> : <ClusterLogs />;
}

function ClusterLogs() {
  const { t } = useI18n();
  const s = t.ui.logs;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const { range, fixed: pageRange } = usePageRange();
  const nowMs = useNow(60_000).getTime();
  const withDate = crossesDays(...uiRangeWindow(range, nowMs));
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const [level, setLevel] = useState("");
  const [kind, setKind] = useState<LogSource>("");
  const router = useRouter();
  const [service, setService] = useState("");
  // 从服务详情点「看日志」过来时（?service=）先按那个服务筛
  useInitialParam("service", setService);
  const [namespace, setNamespace] = useState("");
  useInitialParam("namespace", setNamespace);
  const envGroup = useEnvGroup();
  // 同名的服务在几个环境里都有、点了其中一个时，只看它那个环境的（null = 没点）
  const [env, setEnv] = useState<string | null>(null);
  // 按关键词数日志等于在读正文：没有 logs.read 时不带关键词（后端同样会拒）
  const canSearch = can("logs.read");
  const searchLock = useLockText("logs.read", "do");
  const searchLabel = canSearch || !ready ? s.search : fill(s.searchLocked, { need: searchLock.need });
  const conditions = {
    ...(search && canSearch ? { search } : {}),
    ...(level ? { severities: [LEVEL_PARAM[level]] } : {}),
    ...(service ? { services: [service] } : {}),
    ...(namespace ? { namespace } : {}),
    ...(kind ? { kind } : {}),
    ...(env !== null ? { env } : {}),
    ...(envGroup ? { envGroup } : {}),
  };
  const filter = { ...uiRangeParams(range), ...conditions };
  // 暂停：记下是在哪个集群、哪组条件下停的（集群、条件或时间范围一变就回到实时），固定的时间窗是后端给的这一页的起止
  const scope = pinScope(clusterId, filter);
  const [pinned, setPinned] = useState<LogPin | null>(null);
  const pin = activePin(pinned, scope);
  // 离开停下时的那组条件就丢掉暂停（渲染时按条件调整状态，React 立刻以新状态重渲染）
  if (pinned !== null && keptPin(pinned, scope) === null) setPinned(null);
  const { live, window: fixed } = listSpan(pageRange, pin);
  const pinnedParams = (w: { from: string; to: string }) => ({ ...conditions, startTime: w.from, endTime: w.to, limit: PAGE });
  const canRead = ready && can("logs.read") && envGroup !== null;
  const queryClient = useQueryClient();
  const list = useInfiniteQuery(logPagesQuery(clusterId, fixed ? pinnedParams(fixed) : { ...filter, limit: PAGE }, live, canRead));
  const view = logListView(pin, list);
  const pause = (): PauseStep["kind"] => {
    const step = pauseStep(pin, list, pageRange);
    if (step.kind === "pin") {
      // 把这组条件下正在看的这一页原样放进固定时间窗的缓存（不重取、行不跳），之后不再刷新
      queryClient.setQueryData(logPagesQuery(clusterId, pinnedParams(step.window), false, canRead).queryKey, { pages: [step.page], pageParams: [0] });
      setPinned({ scope, window: step.window });
    }
    // 显示的是上一组条件的占位结果：只停在这组条件的第一份结果上，回来之前显示加载中
    if (step.kind === "wait") setPinned({ scope, window: null });
    return step.kind;
  };
  // 实时时点「加载更早的」：先固定时间窗，换到固定时间窗那份之后再翻一页（记下点的时候那组条件，条件变了就丢掉）
  const moreAfterPin = useRef<string | null>(null);
  useEffect(() => {
    const step = moreAfterPinStep(moreAfterPin.current, scope, fixed !== null, list);
    if (step === "wait") return;
    moreAfterPin.current = null;
    if (step === "fetch") void list.fetchNextPage();
  });
  const onMore = () => {
    if (fixed) void list.fetchNextPage();
    else if (pause() === "pin") moreAfterPin.current = scope;
  };
  const histogram = useQuery({ ...logHistogramQuery(clusterId, filter), enabled: clusterId !== "" && envGroup !== null });
  const rangeParams = uiRangeParams(range);
  const compareOn = service !== "" && can("apm.summary.read") && !!rangeParams.since;
  const compareScope = { ...(namespace ? { namespace } : {}), ...(env !== null ? { env } : {}) };
  const compare = useQuery({ ...apmServiceSeriesQuery(clusterId, service, rangeParams, compareScope), enabled: compareOn && clusterId !== "" });
  // 说不出来、这段时间没有请求的不占地方
  const p95 = compareOn && compare.data?.some((p) => (p.p95Ms ?? 0) > 0) ? compare.data.map((p) => p.p95Ms ?? 0) : undefined;
  const reset = (fn: () => void) => {
    fn();
    setPinned(null);
    moreAfterPin.current = null;
  };
  const filtered = search !== "" || level !== "" || kind !== "" || service !== "" || namespace !== "" || env !== null;
  const se = t.ui.services.env;
  return (
    <main className="content">
      <LogSearch draft={draft} onDraft={setDraft} onSearch={() => reset(() => setSearch(draft.trim()))} label={searchLabel} disabled={!canSearch} />
      {pageRange && <FixedRangeBar from={pageRange.from} to={pageRange.to} backHref={paths.logs(service ? { name: service, namespace: namespace || undefined, env: null } : undefined)} />}
      <LogLevels histogram={histogram.data} level={level} onLevel={(v) => reset(() => setLevel(v))}>
        {search && <Chip on onClick={() => reset(() => { setSearch(""); setDraft(""); })}>{fill(s.filters.searchChip, { q: search })} ✕</Chip>}
        {service && <Chip on onClick={() => reset(() => setService(""))}>{fill(s.filters.chip, { label: s.filters.service, value: service })} ✕</Chip>}
        {kind && <Chip on onClick={() => reset(() => setKind(""))}>{fill(s.filters.chip, { label: s.facets.sources, value: s.sources[kind] })} ✕</Chip>}
        {namespace && <Chip on onClick={() => reset(() => setNamespace(""))}>{fill(s.filters.chip, { label: s.filters.namespace, value: namespace })} ✕</Chip>}
        {env !== null && <Chip on onClick={() => reset(() => setEnv(null))}>{fill(s.filters.chip, { label: se.switchLabel, value: env || se.unlabeled })} ✕</Chip>}
      </LogLevels>
      <LogStrip query={histogram} withDate={withDate} onPick={({ from, to }) => router.push(paths.logs(service ? { name: service, namespace: namespace || undefined, env: null } : undefined, { from, to }))} />
      {p95 && <CompareRow service={service} p95={p95} />}
      <TopErrors clusterId={clusterId} range={range} keepRange={pageRange ? { from: pageRange.from, to: pageRange.to } : {}} service={service} namespace={namespace} env={env} envGroup={envGroup} />
      <LogFacets
        histogram={histogram.data}
        failed={histogram.isError ? (notFetched(histogram) ? t.ui.states.loadFailed : t.ui.states.noSnapshotShort) : ""}
        kind={kind}
        service={service}
        namespace={namespace}
        env={env}
        onKind={(v) => reset(() => setKind(v))}
        onService={(v) => reset(() => setService(v))}
        onNamespace={(v) => reset(() => setNamespace(v))}
        onServiceEnv={(svc, v) => reset(() => { setService(svc); setEnv(v); })}
      />
      <LogList query={list} range={range} searching={search !== "" && canSearch} paused={view.pausedAt} waiting={view.waiting} onPause={() => void pause()} onMore={onMore} onResume={() => setPinned(null)} withDate={withDate} onClearFilters={filtered ? () => reset(() => { setSearch(""); setDraft(""); setLevel(""); setKind(""); setService(""); setNamespace(""); setEnv(null); }) : undefined} />
    </main>
  );
}

/** 选了服务时对照它的 P95，和上面的柱图同一段时间（只是并排对照，不合并数据） */
function CompareRow({ service, p95 }: { service: string; p95: number[] }) {
  const { t } = useI18n();
  return (
    <div className="c12 alignrow">
      <span>{fill(t.ui.logs.compare, { service })}</span>
      <Sparkline values={p95} />
    </div>
  );
}
