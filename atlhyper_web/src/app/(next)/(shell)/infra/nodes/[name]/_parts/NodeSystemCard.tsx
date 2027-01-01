"use client";

/**
 * 硬件与系统：只显示采得到的项（取不到的显示「—」）。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { NodeDetail } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { NodeNics } from "@/ui/infra/NodeNics";
import { Card, Kv } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function NodeSystemCard({ query }: { query: UseQueryResult<NodeDetail> }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.system;
  const or = (v: string) => v || s.none;
  return (
    <Card title={s.title} className="c4">
      <QueryBlock query={query} requireCluster>
        {({ system: sys, node }) => (
          <div className="card-bd">
            <Kv
              rows={[
                [s.cpu, sys.cpuCores > 0 ? fill(s.cpuValue, { cores: sys.cpuCores, arch: or(sys.arch) }) : s.none],
                [s.memory, sys.memoryBytes > 0 ? formatBytes(sys.memoryBytes, 0) : s.none],
                [s.os, or(sys.os)],
                [s.kernel, or(sys.kernel)],
                [s.kubelet, <span className="mono" key="k">{or(sys.kubelet)}</span>],
                [s.uptime, sys.uptimeSeconds > 0 ? spanText(sys.uptimeSeconds, t.ui.about.duration) : s.none],
                [s.nic, <NodeNics key="n" nic={node.nic} />],
                [s.schedule, sys.schedulable ? s.schedulable : s.cordoned],
              ]}
            />
          </div>
        )}
      </QueryBlock>
    </Card>
  );
}
