"use client";

/**
 * 一条链路（/traces/{traceId}）：成没成、哪个环境、花了多久；这条请求经过了谁、时间花在哪；每一步（点开看详情）；这条请求的日志。
 * 单条链路是内容级数据（要 traces.read）。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { apmTraceDetailQuery } from "@/queries/observe-apm";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { EnvTag } from "@/ui/identity/ServiceName";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Pill } from "@/ui/primitives/basic";
import { Card, Empty, PageHeader } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/lib/paths";
import { PathCard } from "./PathCard";
import { StepDetail } from "./StepDetail";
import { TimeCard } from "./TimeCard";
import { TraceLogs } from "./TraceLogs";
import { TraceSteps } from "@/ui/traces/TraceSteps";
import { AskButton } from "@/ui/ask/AskButton";

export function TraceDetailPage() {
  const { t } = useI18n();
  const s = t.ui.traces;
  const d = s.detail;
  const traceId = decodeURIComponent(useParams<{ traceId: string }>().traceId ?? "");
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const query = useQuery(apmTraceDetailQuery(clusterId, traceId, ready && can("traces.read")));
  const insight = useQuery(insightQuery("trace", clusterId, traceId, ready && can("traces.read")));
  const detail = query.data ?? undefined;
  const root = detail?.spans[0];
  useCrumbs([{ label: s.crumb, href: paths.traces() }, { label: root?.operation || (root?.spanName ?? traceId.slice(0, 8)) }]);
  const units = t.ui.services.units;
  const now = useNow(60_000);
  const identityOf = useIdentity();

  if (!can("traces.read")) {
    return (
      <main className="content">
        <div className="c12">
          <Locked need="traces.read" />
        </div>
      </main>
    );
  }
  const failed = detail?.hasError ?? false;
  const services = (detail?.flow.services ?? []).map((x) => identityOf({ name: x.name, namespace: x.namespace || undefined, environment: x.environment || undefined }));
  // 入口那一步是谁做的，它的环境就是这条请求的环境
  const entry = services[detail?.flow.steps[0]?.service ?? 0];
  // 出错的那一步先展开，不用自己找
  const focus = failed ? (detail?.flow.steps.find((x) => x.id === detail.focusSpanId || x.callerId === detail.focusSpanId)?.id ?? "") : "";
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={
          <span className="row wrap">
            <span className="mono">{root?.operation || (root?.spanName ?? traceId)}</span>
            {detail && <Pill tone={failed ? "crit" : "ok"}>{failed ? d.failed : d.ok}</Pill>}
            {entry && <EnvTag of={entry} />}
          </span>
        }
        desc={
          detail && root ? (
            <>
              {fill(d.meta, { time: `${shortDateTime(root.timestamp, now)}${new Date(root.timestamp).toLocaleTimeString([], { hour12: false }).slice(-3)}`, duration: msText(detail.durationMs, units), services: detail.serviceCount, spans: detail.spanCount })} ·{" "}
              <span className="mono">{traceId}</span>
            </>
          ) : (
            <span className="mono">{traceId}</span>
          )
        }
        actions={<AskButton>{d.ask}</AskButton>}
      />
      {/* 成功的那条，结论就是「时间花在哪」；出错的先说错在哪 */}
      {failed && <InsightLine query={insight} />}
      {query.isSuccess && query.data === null ? (
        <Card className="c12">
          <Empty>{d.notFound}</Empty>
        </Card>
      ) : !detail ? (
        <Card className="c12">
          <QueryBlock query={query} requireCluster>{() => null}</QueryBlock>
        </Card>
      ) : (
        <>
          <div className="c12 trace-top">
            <PathCard path={detail.flow.path} services={services} />
            <TimeCard flow={detail.flow} services={services} />
          </div>
          <section className="card c12">
            <TraceSteps key={traceId} flow={detail.flow} totalMs={detail.durationMs} initial={focus} renderDetail={(step) => <StepDetail step={step} spans={detail.spans} />} />
          </section>
          <div className="c12">
            <TraceLogs traceId={traceId} />
          </div>
        </>
      )}
    </main>
  );
}
