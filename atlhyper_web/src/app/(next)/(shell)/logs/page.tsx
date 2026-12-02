"use client";

/**
 * 日志（/logs）：搜索与筛选、每个时段的条数（按级别叠）、左侧的分布、日志正文（要 logs.read）。
 * 时间范围跟顶栏；筛选只在后端做（后端一次只接受一个级别、一个服务）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { insightQuery } from "@/queries/insight";
import { logHistogramQuery, logListQuery, logsSummaryQuery } from "@/queries/observe-logs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { Btn, Chip } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { LEVEL_PARAM, LogFacets } from "./_parts/LogFacets";
import { LogHistogram } from "@/ui/logs/LogHistogram";
import { apmServiceSeriesQuery } from "@/queries/observe-apm";
import { Sparkline } from "@/ui/charts/Sparkline";
import { fill } from "@/ui/format/template";
import { useInitialParam } from "@/ui/hooks/useInitialParam";
import { LogList } from "./_parts/LogList";

const PAGE = 50;
const MAX = 500;

export default function LogsPage() {
  const { t } = useI18n();
  const s = t.ui.logs;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const loginHref = useLoginHref();
  const [range] = useUiRange();
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const [level, setLevel] = useState("");
  const [service, setService] = useState("");
  // 从服务详情点「看日志」过来时（?service=）先按那个服务筛
  useInitialParam("service", setService);
  const [namespace, setNamespace] = useState("");
  const [limit, setLimit] = useState(PAGE);
  // 按关键词数日志等于在读正文：没有 logs.read 时不带关键词（后端同样会拒）
  const canSearch = can("logs.read");
  const filter = {
    ...uiRangeParams(range),
    ...(search && canSearch ? { search } : {}),
    ...(level ? { severities: [LEVEL_PARAM[level]] } : {}),
    ...(service ? { services: [service] } : {}),
    ...(namespace ? { namespace } : {}),
  };
  const histogram = useQuery(logHistogramQuery(clusterId, filter));
  const rangeParams = uiRangeParams(range);
  const compareOn = service !== "" && can("apm.summary.read") && !!rangeParams.since;
  const compare = useQuery({ ...apmServiceSeriesQuery(clusterId, service, rangeParams), enabled: compareOn && clusterId !== "" });
  const summary = useQuery(logsSummaryQuery(clusterId));
  const insight = useQuery(insightQuery("logs", clusterId, "", true, uiRangeParams(range)));
  const list = useQuery(logListQuery(clusterId, { ...filter, limit, offset: 0 }, ready && can("logs.read")));
  const reset = (fn: () => void) => {
    fn();
    setLimit(PAGE);
  };
  const filtered = search !== "" || level !== "" || service !== "" || namespace !== "";
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      <InsightLine query={insight} />
      <section className="card pad c12 qbar">
        <label className="ask-box">
          <Icon name="search" />
          <input
            type="text"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && reset(() => setSearch(draft.trim()))}
            placeholder={canSearch ? s.search : s.searchLocked}
            aria-label={canSearch ? s.search : s.searchLocked}
            disabled={!canSearch}
            autoComplete="off"
          />
          <Btn small icon="spark" href={can("ai.chat") ? paths.ask() : loginHref}>{s.ask}</Btn>
        </label>
        {filtered && (
          <div className="chips">
            {search && <Chip on onClick={() => reset(() => { setSearch(""); setDraft(""); })}>“{search}” ✕</Chip>}
            {level && <Chip on onClick={() => reset(() => setLevel(""))}>{s.filters.level}：{s.levels[level]} ✕</Chip>}
            {service && <Chip on onClick={() => reset(() => setService(""))}>{s.filters.service}：{service} ✕</Chip>}
            {namespace && <Chip on onClick={() => reset(() => setNamespace(""))}>{s.filters.namespace}：{namespace} ✕</Chip>}
          </div>
        )}
      </section>
      <LogHistogram query={histogram} after={<CompareRow service={service} custom={!rangeParams.since} p95={compareOn ? compare.data?.map((p) => p.p95Ms) : undefined} />} />
      <LogFacets
        levels={histogram.data?.levels}
        summary={summary}
        level={level}
        service={service}
        namespace={namespace}
        onLevel={(v) => reset(() => setLevel(v))}
        onService={(v) => reset(() => setService(v))}
        onNamespace={(v) => reset(() => setNamespace(v))}
      />
      <LogList query={list} canMore={limit < MAX} onMore={() => setLimit((n) => Math.min(MAX, n + PAGE))} />
    </main>
  );
}

/** 对照：选了服务时画它的 P95，和上面的直方图同一段时间（只是并排对照，不合并数据） */
function CompareRow({ service, custom, p95 }: { service: string; custom: boolean; p95: number[] | undefined }) {
  const { t } = useI18n();
  const c = t.ui.logs.compare;
  let body: string | null = null;
  if (!service) body = c.pick;
  else if (custom) body = c.custom;
  else if (p95 && p95.every((v) => v === 0)) body = fill(c.empty, { service });
  return (
    <div className="alignrow">
      <span>{body ?? fill(c.title, { service })}</span>
      {body === null && p95 && <Sparkline values={p95} />}
    </div>
  );
}
