"use client";

/**
 * 一个接口慢的请求和全部请求差在哪（相关性分析，后端比对：慢 = 超过 P95，对照的是这段时间的全部请求，含慢的）：
 * 每一项给出它在慢请求与全部请求里各占多少，差别大的在前；没有差别的后端不列，一条都不剩时写没有明显的差别。
 */
import { useQuery } from "@tanstack/react-query";
import type { TraceOperation } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import type { TimeRangeParams } from "@/lib/time-range";
import { apmCorrelationsQuery } from "@/queries/observe-apm";
import { fill } from "@/lib/format/template";
import { MeterValue } from "@/ui/primitives/basic";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 列差别最大的几项 */
const SHOWN = 5;

export function OperationCompare({ clusterId, operation: o, params }: { clusterId: string; operation: TraceOperation; params: TimeRangeParams }) {
  const { t } = useI18n();
  const s = t.ui.traces.compare;
  const query = useQuery(apmCorrelationsQuery(clusterId, { serviceName: o.service, namespace: o.namespace, env: o.environment, operation: o.name, correlationMode: "latency" }, params, true));
  const d = query.data;
  return (
    <section className="op-compare" aria-label={s.title}>
      <h3>{s.title}{d && <small>{fill(s.counts, { slow: d.foregroundCount, all: d.backgroundCount })}</small>}</h3>
      <QueryBlock query={query} requireCluster isEmpty={(x) => !x || x.items.length === 0} empty={d && d.foregroundCount > 0 ? s.same : s.empty}>
        {(x) => x && (
          <>
            <div className="legend">
              <span><i className="warn" />{s.slow}</span>
              <span><i className="s1" />{s.all}</span>
            </div>
            {x.items.slice(0, SHOWN).map((it) => (
              <div key={`${it.field}=${it.value}`}>
                <span className="mono sm">{it.field} = {it.value}</span>
                <MeterValue value={it.fgRatio * 100} tone="warn">{Math.round(it.fgRatio * 100)}%</MeterValue>
                <MeterValue value={it.bgRatio * 100}>{Math.round(it.bgRatio * 100)}%</MeterValue>
              </div>
            ))}
            {x.lowSample && <p className="xs mut2">{s.lowSample}</p>}
          </>
        )}
      </QueryBlock>
    </section>
  );
}
