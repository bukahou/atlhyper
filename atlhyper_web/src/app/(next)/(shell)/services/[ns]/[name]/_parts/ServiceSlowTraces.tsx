"use client";

/**
 * 最近的慢请求（快照里最近 15 分钟的链路，按耗时倒序取 5 条；单条链路要 traces.read）。点一条打开那条链路。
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

export function ServiceSlowTraces({ service }: { service: string }) {
  const { t } = useI18n();
  const s = t.ui.services.detail.slow;
  const can = useCan();
  const ready = useSessionReady();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(apmTracesQuery(clusterId, { service, sort: "duration_desc", limit: 5 }, {}, ready && can("traces.read")));
  return (
    <Card title={s.title} aside={<UiLink href={paths.traces(service)}>{s.all} →</UiLink>} className="c7">
      {!can("traces.read") ? (
        <div className="card-bd">
          <Locked need="traces.read" />
        </div>
      ) : (
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.traces.length === 0} empty={s.empty}>
          {(d) => <TraceTable traces={d.traces} />}
        </QueryBlock>
      )}
    </Card>
  );
}
