"use client";

/**
 * 故障链服务一环的链路证据（要看错误、但没认出是哪一种时）：先写明为什么没认出来（错误率异常的服务与被连带的服务各有说法），再列这段时间返回 5xx 的请求，
 * 并链到这个服务的错误与链路。请求是内容级数据（traces.read），没有时画锁；说明与链接访客也看得到。
 */
import { useQuery } from "@tanstack/react-query";
import type { LaneEvidence } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import type { LaneFocus } from "@/lib/incident/lane-focus";
import { apmTracesQuery } from "@/queries/observe-apm";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { TraceTable } from "@/ui/traces/TraceTable";

export function FailedRequestEvidence({ clusterId, service, why, from, to }: {
  clusterId: string;
  service: NonNullable<LaneEvidence["tracedService"]>;
  why: NonNullable<LaneFocus["failedRequests"]>;
  from: string;
  to: string;
}) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.failed;
  const can = useCan();
  const ready = useSessionReady();
  const allowed = can("traces.read");
  const filter = { service: service.service, namespace: service.namespace || undefined, env: service.environment ?? undefined, statusCode: "5xx", limit: 3 };
  const failed = useQuery(apmTracesQuery(clusterId, filter, { startTime: from, endTime: to }, ready && allowed));
  return (
    <section>
      <h3>{e.title}</h3>
      <p className="mut2 sm">{(why.affected ? e.affected : e.reason)[why.reason]}</p>
      {allowed ? (
        <QueryBlock query={failed} requireCluster isEmpty={(d) => d.traces.length === 0} empty={e.empty}>
          {(d) => <TraceTable traces={d.traces} />}
        </QueryBlock>
      ) : (
        <Locked need="traces.read" />
      )}
      <small>
        <UiLink href={paths.errors({ name: service.service, namespace: service.namespace || undefined, env: service.environment }, { from, to })}>{e.errorsLink}</UiLink>
        {" · "}
        <UiLink href={paths.traces({ name: service.service, namespace: service.namespace || undefined, env: service.environment }, { from, to })}>{e.tracesLink}</UiLink>
      </small>
    </section>
  );
}
