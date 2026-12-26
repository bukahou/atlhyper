"use client";

/**
 * 最说明问题的一两块证据（挑哪几块由后端给）：报错的放出的什么错与样例，变慢的放最慢那条请求每一段花了多久、慢的差在哪，
 * 内存的放走势，反复的放以前几次的时刻。改代码的建议排在最前
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { laneEvidenceQuery } from "@/queries/aiops";
import { apmTraceDetailQuery, apmTracesQuery } from "@/queries/observe-apm";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { SlowDifference } from "@/ui/incidents/ServiceTraceEvidence";
import { ServiceLaneFocus } from "@/ui/incidents/ServiceLaneFocus";
import { paths, type ServiceRef } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Waterfall } from "@/ui/traces/Waterfall";
import { FixSection } from "./FixSection";
import { MemoryFillingCard } from "./MemoryFillingCard";
import { RepeatsCard } from "./RepeatsCard";

interface Props {
  x: IncidentDetail;
  chain: IncidentChain | undefined;
  investigation: IncidentInvestigation | undefined;
  now: Date;
}

export function ProofCards({ x, chain, investigation, now }: Props) {
  const show = new Set(x.showcase);
  // 看的是源头那个服务：事件的主体是入口、Pod 时，链上才有服务
  const lane = chain?.lanes.find((l) => l.entity.kind === "service" && (l.role === "root" || l.role === "local_root")) ?? chain?.lanes.find((l) => l.entity.kind === "service" && l.onsetIndex !== null);
  return (
    <>
      <FixSection id={x.id} reportId={investigation?.reportId ?? 0} fixes={investigation?.findings.codeFixes ?? []} />
      <MemoryFillingCard x={x} now={now} />
      {chain && lane && show.has("slow_request") && <SlowRequest x={x} chain={chain} lane={lane.entity.key} now={now} />}
      {chain && lane && show.has("errors") && <Errors x={x} chain={chain} lane={lane} />}
      {show.has("repeats") && <RepeatsCard x={x} chain={chain} now={now} />}
    </>
  );
}

type Lane = IncidentChain["lanes"][number];

/** 出的什么错：与那一处的证据同一份（认出了是哪一种错误就画那一种，没有就画失败的请求） */
function Errors({ x, chain, lane }: { x: IncidentDetail; chain: IncidentChain; lane: Lane }) {
  const { t } = useI18n();
  const query = useQuery(laneEvidenceQuery(x.id, lane.entity.key));
  return (
    <Card title={t.ui.glance.proof.errors} aside={<span className="mono">{lane.entity.name}</span>} className="c12">
      <QueryBlock query={query}>
        {(e) => (
          <div className="evidence-grid g-proof">
            <ServiceLaneFocus clusterId={x.clusterId} evidence={e} name={lane.entity.name} namespace={lane.entity.namespace} window={chain.window} />
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}

/** 最慢的那条请求：默认只画最费时的一条路，点开看全；旁边写慢的和全部请求差在哪。时间段取事件自己的时间轴 */
function SlowRequest({ x, chain, lane, now }: { x: IncidentDetail; chain: IncidentChain; lane: string; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.glance.proof;
  const allowed = useCan()("traces.read");
  const ready = useSessionReady();
  const evidence = useQuery(laneEvidenceQuery(x.id, lane));
  const s = evidence.data?.tracedService;
  const service: ServiceRef | undefined = s ? { name: s.service, namespace: s.namespace || undefined, env: s.environment } : undefined;
  const range = { startTime: chain.window.from, endTime: chain.window.to };
  // 说得出是哪个接口变慢的只看那个接口，不拿别的接口碰巧更慢的一次来说明
  const operation = evidence.data?.slowOperation;
  const slowest = useQuery({
    ...apmTracesQuery(x.clusterId, { service: service?.name, namespace: service?.namespace, ...(service?.env != null ? { env: service.env } : {}), ...(operation ? { operation } : {}), sort: "duration_desc", limit: 1 }, range, ready && allowed),
    enabled: ready && allowed && !!service,
  });
  const top = slowest.data?.traces[0];
  const trace = useQuery({ ...apmTraceDetailQuery(x.clusterId, top?.traceId ?? "", ready && allowed), enabled: ready && allowed && !!top });
  const [picked, setPicked] = useState("");
  if (ready && !allowed) {
    return (
      <Card title={c.slow} className="c12">
        <Locked need="traces.read" />
      </Card>
    );
  }
  if (!evidence.data) {
    // 还不知道看哪个服务的请求：先等（或没取到）那一处的证据
    return (
      <Card title={c.slow} className="c12">
        <QueryBlock query={evidence}>{() => null}</QueryBlock>
      </Card>
    );
  }
  if (!service) return null;
  return (
    <Card title={c.slow} aside={top && <span>{fill(c.slowAside, { at: shortDateTime(top.timestamp, now), d: msText(top.durationMs, t.ui.services.units) })}</span>} className="c12">
      <QueryBlock query={slowest} isEmpty={(d) => d.traces.length === 0} empty={c.slowEmpty}>
        {() => (
          <QueryBlock query={trace}>
            {(d) => d && <Waterfall spans={d.spans} only={d.slowPath} repeats={d.repeats} totalMs={d.durationMs} selected={picked} slowest={d.slowestSpanId} onSelect={setPicked} />}
          </QueryBlock>
        )}
      </QueryBlock>
      {top && (
        <div className="g-li">
          <span />
          <UiLink className="ed-link" href={paths.trace(top.traceId)}>{c.slowOpen} →</UiLink>
        </div>
      )}
      {service && (
        <div className="evidence-grid g-proof">
          <SlowDifference clusterId={x.clusterId} service={service} from={range.startTime} to={range.endTime} />
        </div>
      )}
    </Card>
  );
}
