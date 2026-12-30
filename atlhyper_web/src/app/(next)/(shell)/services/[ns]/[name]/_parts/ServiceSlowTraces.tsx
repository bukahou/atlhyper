"use client";

/**
 * 这段时间最慢的请求（顶栏的时间窗，按耗时倒序取 5 条；单条链路要 traces.read）。点一条打开那条链路。
 * 按服务名 + 命名空间 + 环境取（两个命名空间、两个环境里同名的服务各是各的）。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { apmTracesQuery } from "@/queries/observe-apm";
import { UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/ui/paths";
import { TraceTable } from "@/ui/traces/TraceTable";
import { uiRangeParams, useRangeCrossesDays, useUiRange } from "@/ui/hooks/useUiRange";

/** env：与详情同一个环境（空串 = 未标环境；undefined = 不按环境筛） */
export function ServiceSlowTraces({ service, namespace, env, className }: { service: string; namespace: string; env?: string; className: string }) {
  const { t } = useI18n();
  const s = t.ui.services.detail.slow;
  const can = useCan();
  const ready = useSessionReady();
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const withDate = useRangeCrossesDays();
  const query = useQuery(apmTracesQuery(clusterId, { service, namespace, env, sort: "duration_desc", limit: 5 }, uiRangeParams(range), ready && can("traces.read")));
  return (
    <Card title={s.title} aside={<UiLink href={paths.traces({ name: service, namespace, env })}>{s.all} →</UiLink>} className={`svc-slow ${className}`}>
      {!can("traces.read") ? (
        <div className="card-bd">
          <Locked need="traces.read" />
        </div>
      ) : (
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.traces.length === 0} empty={s.empty}>
          {(d) => <TraceTable traces={d.traces} withDate={withDate} />}
        </QueryBlock>
      )}
    </Card>
  );
}
