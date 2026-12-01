"use client";

/**
 * 一条链路（/next/traces/{traceId}）：入口操作与结果、总耗时与经过几个服务、瀑布图、选中的那一段、这条请求的日志。
 * 单条链路是内容级数据（要 traces.read）。
 */
import { useState } from "react";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { apmTraceDetailQuery } from "@/queries/observe-apm";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { Btn, Pill } from "@/ui/primitives/basic";
import { Card, Empty, PageHeader } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { SpanCard } from "./_parts/SpanCard";
import { TraceLogs } from "./_parts/TraceLogs";
import { Waterfall } from "@/ui/traces/Waterfall";

export default function TraceDetailPage() {
  const { t } = useI18n();
  const s = t.ui.traces;
  const d = s.detail;
  const traceId = decodeURIComponent(useParams<{ traceId: string }>().traceId ?? "");
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  const ready = useSessionReady();
  const loginHref = useLoginHref();
  const query = useQuery(apmTraceDetailQuery(clusterId, traceId, ready && can("traces.read")));
  const insight = useQuery(insightQuery("trace", clusterId, traceId, ready && can("traces.read")));
  const detail = query.data ?? undefined;
  const root = detail?.spans[0];
  useCrumbs([{ label: s.crumb, href: paths.traces() }, { label: root?.spanName ?? traceId.slice(0, 8) }]);
  const [picked, setPicked] = useState("");
  const selected = detail?.spans.find((x) => x.spanId === picked) ?? detail?.spans.find((x) => x.statusCode === "Error") ?? root;
  const units = t.ui.services.units;

  if (!can("traces.read")) {
    return (
      <main className="content">
        <div className="c12">
          <Locked need="traces.read" />
        </div>
      </main>
    );
  }
  const failed = detail?.spans.some((x) => x.statusCode === "Error") ?? false;
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={
          <span className="row wrap">
            <span className="mono">{root?.spanName ?? traceId}</span>
            {detail && <Pill tone={failed ? "crit" : "ok"}>{failed ? d.failed : d.ok}</Pill>}
          </span>
        }
        desc={
          detail && root ? (
            <>
              {fill(d.meta, { time: new Date(root.timestamp).toLocaleTimeString([], { hour12: false }), duration: msText(detail.durationMs, units), services: detail.serviceCount, spans: detail.spanCount })} ·{" "}
              <span className="mono">{traceId}</span>
            </>
          ) : (
            <span className="mono">{traceId}</span>
          )
        }
        actions={<Btn small icon="spark" href={can("ai.chat") ? paths.ask() : loginHref}>{d.ask}</Btn>}
      />
      <InsightLine query={insight} />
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
          <section className="card c8">
            <header className="card-hd">
              <h2>{d.waterfall}</h2>
              <span>{d.waterfallSub}</span>
            </header>
            <Waterfall spans={detail.spans} totalMs={detail.durationMs} selected={selected?.spanId ?? ""} onSelect={setPicked} />
          </section>
          <div className="col c4">
            <SpanCard span={selected} />
            <TraceLogs traceId={traceId} />
          </div>
        </>
      )}
    </main>
  );
}
