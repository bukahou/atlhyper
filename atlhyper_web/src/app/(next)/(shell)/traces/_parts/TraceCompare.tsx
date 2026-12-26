"use client";

/**
 * 慢请求和全部请求差在哪（相关性分析，后端比对：慢 = 超过 P95，对照的是这段时间的全部请求（含慢的）；后端没有结果时为 null，显示空状态）：
 * 每一项给出它在慢请求与全部请求里各占多少，按差别从大到小；没有差别的后端不列，一条都不剩时写没有明显的差别。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { CorrelationResult } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Meter } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LoadFailed, type FailedQuery } from "@/ui/states/LoadFailed";

/** noService：这段时间没有带链路的服务，不查、直接显示空状态（否则查询一直不发，卡在加载） */
export function TraceCompare({ query, noService, blockedBy }: { query: UseQueryResult<CorrelationResult | null>; noService?: boolean; /** 不知道该看哪个服务时：没取到的那一份 */ blockedBy?: FailedQuery }) {
  const { t } = useI18n();
  const s = t.ui.traces.compare;
  const d = query.data;
  return (
    <Card title={s.title} aside={d ? <span>{fill(s.counts, { slow: d.foregroundCount, all: d.backgroundCount })}</span> : undefined} className="c5" pad>
      {noService ? <Empty>{s.empty}</Empty> : blockedBy ? <LoadFailed query={blockedBy} /> : <QueryBlock query={query} requireCluster isEmpty={(x) => !x || x.items.length === 0} empty={d && d.foregroundCount > 0 ? s.same : s.empty}>
        {(x) => x && (
          <>
            <div className="legend" style={{ marginBottom: 8 }}>
              <span><i className="crit" />{s.slow}</span>
              <span><i className="s1" />{s.all}</span>
            </div>
            {x.items.slice(0, 5).map((it) => (
              <div key={`${it.field}=${it.value}`} style={{ display: "grid", gap: 4, marginBottom: 10 }}>
                <span className="mono sm">{it.field} = {it.value}</span>
                <span className="sp"><Meter value={it.fgRatio * 100} tone="crit" /><em>{Math.round(it.fgRatio * 100)}%</em></span>
                <span className="sp"><Meter value={it.bgRatio * 100} /><em>{Math.round(it.bgRatio * 100)}%</em></span>
              </div>
            ))}
            {x.lowSample && <p className="xs mut2">{s.lowSample}</p>}
          </>
        )}
      </QueryBlock>}
    </Card>
  );
}
