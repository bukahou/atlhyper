"use client";

/**
 * 故障链服务一环的链路证据：这段时间最慢的两条请求、慢的和快的差在哪（相关性分析）。
 * 都是内容级数据（traces.read），时间段取故障链的时间轴；接口与服务详情、链路页同一份。
 */
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { apmCorrelationsQuery, apmTracesQuery } from "@/queries/observe-apm";
import { useSessionReady } from "@/hooks/useSessionReady";
import { fill } from "@/ui/format/template";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { TraceTable } from "@/ui/traces/TraceTable";

export function ServiceTraceEvidence({ service, from, to }: { service: string; from: string; to: string }) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.traces;
  const can = useCan();
  const ready = useSessionReady();
  const { clusterId } = useCurrentCluster();
  const allowed = ready && can("traces.read");
  const range = { startTime: from, endTime: to };
  const slow = useQuery(apmTracesQuery(clusterId, { service, sort: "duration_desc", limit: 2 }, range, allowed));
  const diff = useQuery(apmCorrelationsQuery(clusterId, { serviceName: service, correlationMode: "latency" }, range, allowed));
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
                      <small>{fill(e.diffLine, { slow: Math.round(it.fgRatio * 100), fast: Math.round(it.bgRatio * 100) })}</small>
                    </span>
                  </li>
                ))}
              </ul>
            )
          }
        </QueryBlock>
      </section>
    </>
  );
}
