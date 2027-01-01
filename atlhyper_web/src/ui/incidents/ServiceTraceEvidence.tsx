"use client";

/**
 * 故障链服务一环的链路证据：这段时间最慢的两条请求、慢的和快的差在哪（相关性分析）。
 * 都是内容级数据（traces.read），时间段取故障链的时间轴；接口与服务详情、链路页同一份。
 */
import type { ServiceRef } from "@/lib/paths";
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { apmCorrelationsQuery, apmTracesQuery } from "@/queries/observe-apm";
import { useSessionReady } from "@/hooks/useSessionReady";
import { fill } from "@/lib/format/template";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { TraceTable } from "@/ui/traces/TraceTable";

export function ServiceTraceEvidence({ clusterId, service, from, to }: { clusterId: string; service: ServiceRef; from: string; to: string }) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.traces;
  const can = useCan();
  const ready = useSessionReady();
  const allowed = ready && can("traces.read");
  const range = { startTime: from, endTime: to };
  const slow = useQuery(apmTracesQuery(clusterId, { service: service.name, ...scopeOf(service), sort: "duration_desc", limit: 2 }, range, allowed));
  if (!can("traces.read")) {
    return (
      <section>
        <h3>{e.slowTitle}</h3>
        <Locked need="traces.read" />
      </section>
    );
  }
  return (
    <>
      <section>
        <h3>{e.slowTitle}</h3>
        <QueryBlock query={slow} requireCluster isEmpty={(d) => d.traces.length === 0} empty={e.slowEmpty}>
          {(d) => <TraceTable traces={d.traces} />}
        </QueryBlock>
      </section>
      <SlowDifference clusterId={clusterId} service={service} from={from} to={to} />
    </>
  );
}

/** 同名的服务不止一个：命名空间与环境一起带上，不把别的环境的请求当成这一个的 */
const scopeOf = (s: ServiceRef) => ({ ...(s.namespace ? { namespace: s.namespace } : {}), ...(s.env != null ? { env: s.env } : {}) });

/** 慢的请求和全部请求差在哪；要 traces.read，没有权限时由调用方画锁 */
export function SlowDifference({ clusterId, service, from, to }: { clusterId: string; service: ServiceRef; from: string; to: string }) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.traces;
  const allowed = useCan()("traces.read");
  const ready = useSessionReady();
  const diff = useQuery(apmCorrelationsQuery(clusterId, { serviceName: service.name, ...scopeOf(service), correlationMode: "latency" }, { startTime: from, endTime: to }, ready && allowed));
  return (
    <section>
      <h3>{e.diffTitle}</h3>
      <QueryBlock query={diff} requireCluster isEmpty={(x) => !x || x.items.length === 0} empty={e.diffEmpty}>
        {(x) =>
          x && (
            <ul>
              {x.items.slice(0, 3).map((it) => (
                <li key={`${it.field}=${it.value}`}>
                  <span>
                    <span className="mono">{it.field} = {it.value}</span>
                    <small>{fill(e.diffLine, { slow: Math.round(it.fgRatio * 100), all: Math.round(it.bgRatio * 100) })}</small>
                  </span>
                </li>
              ))}
            </ul>
          )
        }
      </QueryBlock>
    </section>
  );
}
