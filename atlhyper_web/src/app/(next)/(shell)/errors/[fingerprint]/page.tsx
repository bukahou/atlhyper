"use client";

/**
 * 一种错误（/errors/{fingerprint}）：类型、状态与服务；结论；四个数；每个时段出现几次（下面列同一段时间被终止的容器）；
 * 都出在哪；出错的位置；以前出现过的几回；样例请求；同一条请求的日志。
 * 次数、趋势、分布访客也能看；堆栈与样例要 traces.read，日志要 logs.read（后端按权限给，这里按 locks 显示锁）。
 */
import { useParams } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { errorDetailQuery, markErrorKnownMutation } from "@/queries/errors";
import { errorCodeQuery } from "@/queries/code";
import type { TimeRangeParams } from "@/lib/time-range";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { StackedBars } from "@/ui/charts/StackedBars";
import { errorStateTone, bucketTimes, errorAskDraft, errorSubline, errorTitle } from "@/ui/errors/format";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { Btn, MeterValue, Pill, Tag } from "@/ui/primitives/basic";
import { Card, Empty, PageHeader, Stat } from "@/ui/primitives/layout";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths, type PathRange } from "@/ui/paths";
import { ErrorStackCard } from "./_parts/ErrorStackCard";
import { CodeOriginCard } from "./_parts/CodeOriginCard";
import { EpisodesCard, LogsCard, SamplesCard } from "./_parts/ErrorSideCards";
import { CodeChangesCard } from "@/ui/code/CodeChangesCard";
import { AskButton } from "@/ui/ask/AskButton";
import { setAskDraft } from "@/ui/ask/pending";

export default function ErrorDetailPage() {
  const { t } = useI18n();
  const s = t.ui.errors;
  const fingerprint = decodeURIComponent(useParams<{ fingerprint: string }>().fingerprint ?? "");
  const { clusterId } = useCurrentCluster();
  const { range, fixed } = usePageRange(t.ui.time.fixedRangeLock);
  // 地址里带了一段时间时，这一页跳到别的错误、错误列表、链路、日志都带着它
  const keepRange: PathRange = fixed ? { from: fixed.from, to: fixed.to } : {};
  const query = useQuery(errorDetailQuery(clusterId, fingerprint, uiRangeParams(range)));
  const insight = useQuery(insightQuery("error", clusterId, fingerprint, true, uiRangeParams(range)));
  const d = query.data;
  useCrumbs([{ label: s.crumb, href: paths.errors(undefined, keepRange) }, { label: d ? errorTitle(d.group, s.table) : fingerprint }]);

  const notFound = !d && query.isError && isAxiosError(query.error) && query.error.response?.status === 404;
  if (notFound) {
    return (
      <main className="content">
        <div className="c12">
          <Empty>{s.detail.notFound}</Empty>
        </div>
      </main>
    );
  }
  return (
    <main className="content">
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.error(fingerprint)} />}
      <QueryBlock query={query} requireCluster>
        {(detail) => <ErrorDetailBody d={detail} clusterId={clusterId} range={uiRangeParams(range)} keepRange={keepRange} insight={<InsightLine query={insight} />} />}
      </QueryBlock>
    </main>
  );
}

function ErrorDetailBody({ d, clusterId, range, keepRange, insight }: {
  d: ErrorGroupDetail;
  clusterId: string;
  range: TimeRangeParams;
  keepRange: PathRange;
  insight: React.ReactNode;
}) {
  const { t } = useI18n();
  const s = t.ui.errors;
  const x = s.detail;
  const can = useCan();
  // 代码位置与新旧判断：要调 GitHub，懒加载（不拖慢详情本身）；调用栈与样例是内容级，没有 traces.read 时不发
  const canCode = can("code.read");
  const codeQuery = useQuery(errorCodeQuery(clusterId, d.group.fingerprint, range, canCode && !d.locks.content));
  const codeTarget = { namespace: d.group.namespace, service: d.group.service, env: d.group.environment };
  const code = { query: codeQuery, canRead: canCode, clusterId, target: codeTarget };
  const now = useNow(60_000);
  const g = d.group;
  const known = useMutation(markErrorKnownMutation());
  const markKnown = () =>
    known.mutate({ clusterId, fingerprint: g.fingerprint }, { onSuccess: () => toast(x.actions.knownToast), onError: () => toast.error(x.actions.failed) });
  const open = d.episodes[0] && d.episodes[0].endedAt === "" ? d.episodes[0] : null;
  const times = bucketTimes(d.from, d.stepSeconds, g.series.length);
  const tone = d.quiet ? "" : errorStateTone(g.state, g.class);

  return (
    <>
      <PageHeader
        className="c12"
        title={
          <span className="row wrap">
            <span className="mono">{errorTitle(g, s.table)}</span>
            <Pill tone={tone} pulse={tone === "crit"}>
              {d.quiet ? x.quiet : s.states[g.state]}
            </Pill>
            <Tag line>{g.service}</Tag>
            {g.class === "client" && <Tag line>{s.classes.client}</Tag>}
          </span>
        }
        desc={errorSubline(g, s.table, g.sampleMessage) ? <span className="mono">{errorSubline(g, s.table, g.sampleMessage)}</span> : undefined}
        actions={
          <div className="row wrap">
            <Btn small icon="trace" href={paths.traces(g.service, keepRange)}>{x.actions.traces}</Btn>
            <Btn small icon="logs" href={paths.logs(g.service, keepRange)}>{x.actions.logs}</Btn>
            <AskButton onClick={() => setAskDraft(errorAskDraft(g, x.actions.askQ, x.actions.askQNoType, s.table))}>{x.actions.ask}</AskButton>
            {g.known ? (
              <Btn small disabled>{x.actions.isKnown}</Btn>
            ) : can("incident.manage") ? (
              <Btn small onClick={markKnown} disabled={known.isPending}>{x.actions.known}</Btn>
            ) : (
              <LockedAction need="incident.manage">{x.actions.known}</LockedAction>
            )}
          </div>
        }
      />
      {g.related.map((r) => (
        <div key={r.fingerprint} className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{fill(s.related[r.direction] ?? "", { service: r.service })}</span>
          <Btn small href={paths.error(r.fingerprint, keepRange)}>{s.related.open}</Btn>
        </div>
      ))}
      {d.splitInto.length > 0 && (
        <div className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{fill(x.splitInto[d.splitBy] ?? "", { n: d.splitInto.length })}</span>
          {d.splitInto.map((r) => (
            <Btn key={r.fingerprint} small href={paths.error(r.fingerprint, keepRange)}>
              {fill(x.splitOpen[d.splitBy] ?? "", { namespace: r.namespace, env: r.environment || t.ui.services.env.unlabeled, type: r.errorType })}
            </Btn>
          ))}
        </div>
      )}
      {d.regrouped && (
        <div className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{x.regrouped}</span>
          <Btn small href={paths.errors(g.service, keepRange)}>{fill(x.regroupedLink, { service: g.service })}</Btn>
        </div>
      )}
      {insight}
      <Stat
        label={x.stats.count}
        value={grouped(g.count)}
        unit={x.stats.countUnit}
        note={open ? fill(x.stats.countSince, { at: shortDateTime(open.startedAt, now) }) : s.stats.occurrencesNote}
        tone={tone}
      />
      <Stat label={x.stats.affected} value={grouped(g.affectedRequests.count)} unit={x.stats.affectedUnit} note={fill(x.stats.affectedNote, { service: g.service, pct: g.affectedRequests.pct })} />
      <Stat label={x.stats.first} value={shortDateTime(g.firstSeen, now)} />
      <Stat label={x.stats.episodes} value={grouped(d.episodes.length)} unit={x.stats.episodesUnit} note={fill(x.stats.episodesNote, { hours: d.rules.quietHours })} />

      <section className="card cc c8">
        <div className="cc-hd">
          <div>
            <b>{x.chart.title}</b>
            <span>{d.kills.length > 0 ? x.chart.killed : ""}</span>
          </div>
          <strong>
            {grouped(g.count)}
            <small>{x.stats.countUnit}</small>
          </strong>
        </div>
        <StackedBars
          points={g.series.map((n) => ({ n }))}
          times={times}
          layers={[{ key: "n", label: x.chart.title, color: "var(--crit)" }]}
          label={x.chart.title}
          empty={x.chart.empty}
          format={(v) => fill(s.chart.unit, { n: grouped(v) })}
          tickLabel={d.stepSeconds >= 3600 ? (iso) => shortDateTime(iso, now) : undefined}
        />
        {d.kills.length > 0 && (
          <div className="chain-ft">
            {d.kills.map((k) => (
              <span key={`${k.pod}/${k.container}/${k.at}`} className="chip">
                {fill(x.chart.kill, { at: shortDateTime(k.at, now), pod: k.pod, reason: k.reason })}
              </span>
            ))}
          </div>
        )}
      </section>

      <Card title={x.dims.title} aside={<span>{x.dims.aside}</span>} className="c4">
        {d.dimensions.length === 0 && d.dimensionsOnly.length === 0 ? (
          <Empty>{x.dims.empty}</Empty>
        ) : (
          <div className="card-bd">
            {/* 只有一个取值的维度（后端分好）写成一句，不列永远 100% 的比例 */}
            {d.dimensionsOnly.length > 0 && (
              <p className="sm brk">{fill(x.dims.only, { list: d.dimensionsOnly.map((o) => fill(x.dims.onlyItem, { field: x.dims.fields[o.field] ?? o.field, value: o.value })).join(x.dims.onlySep) })}</p>
            )}
            {d.dimensions.map((dim) => (
              <div key={`${dim.field}/${dim.value}`} className="dep">
                <span className="mono clip" title={dim.value}>{`${x.dims.fields[dim.field] ?? dim.field} ${dim.value}`}</span>
                <MeterValue value={dim.pct} tone={dim.pct >= 100 ? "crit" : ""}>
                  {dim.pct}%
                </MeterValue>
                <em>{grouped(dim.count)}</em>
              </div>
            ))}
          </div>
        )}
      </Card>

      <div className="col c7">
        <ErrorStackCard d={d} code={code} />
        <CodeOriginCard {...code} contentLocked={d.locks.content} />
        <CodeChangesCard params={{ namespace: d.group.namespace, service: d.group.service, ...d.codeWindow }} />
        <EpisodesCard d={d} />
      </div>
      <div className="col c5">
        <SamplesCard d={d} keepRange={keepRange} />
        <LogsCard d={d} keepRange={keepRange} />
      </div>
    </>
  );
}
