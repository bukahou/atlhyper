"use client";

/**
 * 这条请求的日志（按 TraceId 关联；要 logs.read）。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { logEnvironment, logNamespace } from "@/ui/logs/log-source";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { traceLogsQuery } from "@/queries/observe-logs";
import { Dot } from "@/ui/primitives/basic";
import { rowTime } from "@/lib/format/time";
import { logLevelTone } from "@/ui/logs/log-level";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function TraceLogs({ traceId }: { traceId: string }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const can = useCan();
  const ready = useSessionReady();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(traceLogsQuery(clusterId, traceId, 50, ready && can("logs.read")));
  return (
    <Card title={d.logs}>
      {!can("logs.read") ? (
        <div className="card-bd">
          <Locked need="logs.read" />
        </div>
      ) : (
        <QueryBlock query={query} requireCluster isEmpty={(x) => x.length === 0} empty={d.noLogs}>
          {(logs) =>
            logs.map((e, i) => (
              <div key={`${e.timestamp}-${i}`} className="inc">
                <Dot tone={logLevelTone(e.level)} />
                <b className="mono sm">{e.body}</b>
                <span>
                  {rowTime(e.timestamp, false)}{" "}
                  {e.serviceName && <ServiceName name={e.serviceName} namespace={logNamespace(e)} environment={logEnvironment(e)} small />}
                </span>
              </div>
            ))
          }
        </QueryBlock>
      )}
    </Card>
  );
}
