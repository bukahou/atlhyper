"use client";

/**
 * 日志（/logs）：出现最多的几种错误、搜索与筛选、每个时段的条数（按级别叠）、左侧的分布、日志正文（要 logs.read）。
 * 时间范围跟顶栏；地址里带了 ?from=&to= 时只看那一段（不跟顶栏，见 usePageRange）：列表不刷新，展开与往前翻都在这一段里，没有暂停。
 * 筛选只在后端做（后端一次只接受一个级别、一个服务）。
 * 列表实时刷新；展开一行或往前翻时暂停：时间窗固定成后端给的这一页的起止，往前翻的页都在同一段时间里，集群、筛选或时间范围一变就回到实时
 * （暂停与「加载更早的」都丢掉，再回到原来的条件也是实时）。
 * 选了服务时对照它的 P95：与日志同一个命名空间与环境（没选 = 不分命名空间 / 全部环境）。
 * 换了条件、新结果还没回来时点暂停，不固定上一组条件留着的占位结果：停在这组条件的第一份结果上、回来之前显示加载中（见 ui/logs/log-pause.ts）。
 */
import { useEffect, useRef, useState } from "react";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { insightQuery } from "@/queries/insight";
import { logHistogramQuery, logPagesQuery } from "@/queries/observe-logs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { uiRangeParams, uiRangeWindow } from "@/ui/hooks/useUiRange";
import { useNow } from "@/ui/hooks/useNow";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { crossesDays } from "@/ui/format/time";
import { paths } from "@/ui/paths";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { Chip } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { LEVEL_PARAM, LogFacets } from "./_parts/LogFacets";
import { LogHistogram } from "@/ui/logs/LogHistogram";
import { LogsOf } from "@/ui/logs/LogsOf";
import { apmServiceSeriesQuery } from "@/queries/observe-apm";
import { Sparkline } from "@/ui/charts/Sparkline";
import { fill } from "@/ui/format/template";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { useInitialParam } from "@/ui/hooks/useInitialParam";
import { viewErrorCode, notFetched } from "@/lib/view-error";
import { LogList } from "./_parts/LogList";
import { MachineLogs } from "./_parts/MachineLogs";
import { TopErrors } from "./_parts/TopErrors";
import { AskButton } from "@/ui/ask/AskButton";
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
  // 那句结论与柱图同一组筛选（后端按同一组参数现查，落到同一份缓存）；跟着柱图一起刷新，两处的条数才对得上
  const insightFilter = {
    ...(search && canSearch ? { query: search } : {}),
    ...(level ? { level: LEVEL_PARAM[level] } : {}),
    ...(service ? { service } : {}),
    ...(namespace ? { namespace } : {}),
    ...(env !== null ? { env } : {}),
    env_group: envGroup ?? "",
  };
  const insight = useQuery({ ...insightQuery("logs", clusterId, "", !histogram.isPending, uiRangeParams(range), insightFilter), refetchInterval: false, staleTime: 0 });
  const { refetch: refetchInsight } = insight;
  const chartAt = histogram.dataUpdatedAt;
  const lastChartAt = useRef(0);
  useEffect(() => {
    // 第一份由上面的 enabled 取；之后柱图每换一份，结论跟着取一次
    if (chartAt > 0 && lastChartAt.current > 0 && chartAt !== lastChartAt.current) void refetchInsight();
    lastChartAt.current = chartAt;
  }, [chartAt, refetchInsight]);
  const reset = (fn: () => void) => {
    fn();
    setPinned(null);
    moreAfterPin.current = null;
  };
  const filtered = search !== "" || level !== "" || service !== "" || namespace !== "" || env !== null;
  const se = t.ui.services.env;
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} actions={<LogsOf machine="" />} />
      {pageRange && <FixedRangeBar from={pageRange.from} to={pageRange.to} backHref={paths.logs(service ? { name: service, namespace: namespace || undefined, env: null } : undefined)} />}
      <InsightLine query={insight} />
      <TopErrors clusterId={clusterId} range={range} keepRange={pageRange ? { from: pageRange.from, to: pageRange.to } : {}} service={service} namespace={namespace} env={env} envGroup={envGroup} />
      <section className="card pad c12 qbar">
        <label className="ask-box">
          <Icon name="search" />
          <input
            type="text"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && reset(() => setSearch(draft.trim()))}
            placeholder={searchLabel}
            aria-label={searchLabel}
            disabled={!canSearch}
            autoComplete="off"
          />
          <AskButton>{s.ask}</AskButton>
        </label>
        {filtered && (
          <div className="chips">
            {search && <Chip on onClick={() => reset(() => { setSearch(""); setDraft(""); })}>{fill(s.filters.searchChip, { q: search })} ✕</Chip>}
            {level && <Chip on onClick={() => reset(() => setLevel(""))}>{fill(s.filters.chip, { label: s.filters.level, value: s.levels[level] })} ✕</Chip>}
            {service && <Chip on onClick={() => reset(() => setService(""))}>{fill(s.filters.chip, { label: s.filters.service, value: service })} ✕</Chip>}
            {namespace && <Chip on onClick={() => reset(() => setNamespace(""))}>{fill(s.filters.chip, { label: s.filters.namespace, value: namespace })} ✕</Chip>}
            {env !== null && <Chip on onClick={() => reset(() => setEnv(null))}>{fill(s.filters.chip, { label: se.switchLabel, value: env || se.unlabeled })} ✕</Chip>}
          </div>
        )}
      </section>
      <LogHistogram query={histogram} after={<CompareRow service={service} custom={!rangeParams.since} noTraces={compareOn && viewErrorCode(compare.error) === "not_found"} p95={compareOn ? compare.data?.map((p) => p.p95Ms) : undefined} />} />
      <LogFacets
        histogram={histogram.data}
        failed={histogram.isError ? (notFetched(histogram) ? t.ui.states.loadFailed : t.ui.states.noSnapshotShort) : ""}
        level={level}
        service={service}
        namespace={namespace}
        env={env}
        onLevel={(v) => reset(() => setLevel(v))}
        onService={(v) => reset(() => setService(v))}
        onNamespace={(v) => reset(() => setNamespace(v))}
        onServiceEnv={(svc, v) => reset(() => { setService(svc); setEnv(v); })}
      />
      <LogList query={list} range={range} searching={search !== "" && canSearch} paused={view.pausedAt} waiting={view.waiting} onPause={() => void pause()} onMore={onMore} onResume={() => setPinned(null)} withDate={withDate} onClearFilters={filtered ? () => reset(() => { setSearch(""); setDraft(""); setLevel(""); setService(""); setNamespace(""); setEnv(null); }) : undefined} />
    </main>
  );
}

/** 对照：选了服务时画它的 P95，和上面的直方图同一段时间（只是并排对照，不合并数据） */
function CompareRow({ service, custom, noTraces, p95 }: { service: string; custom: boolean; noTraces: boolean; p95: number[] | undefined }) {
  const { t } = useI18n();
  const c = t.ui.logs.compare;
  let body: string | null = null;
  if (!service) body = c.pick;
  else if (custom) body = c.custom;
  else if (noTraces) body = fill(c.noTraces, { service });
  else if (p95 && p95.every((v) => v === 0)) body = fill(c.empty, { service });
  return (
    <div className="alignrow">
      <span>{body ?? fill(c.title, { service })}</span>
      {body === null && p95 && <Sparkline values={p95} />}
    </div>
  );
}
