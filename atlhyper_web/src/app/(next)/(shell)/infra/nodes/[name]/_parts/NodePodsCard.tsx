"use client";

/**
 * 这个节点上的 Pod：按内存用量从高到低（后端排）；内存显示占上限的比例，没设上限的说「没设上限」。
 * 状态文字按后端给的原因代码与阶段出中日文。个数取节点详情给的（没结束的 / 已结束的，与节点表同一口径）。
 */
import { useQuery } from "@tanstack/react-query";
import type { PodItem } from "@/types/cluster";
import { useI18n } from "@/i18n/context";
import { nodePodsQuery } from "@/queries/infra";
import { fill } from "@/ui/format/template";
import { Dot, MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/ui/paths";

const LEVEL_TONE: Record<string, Tone> = { error: "crit", warning: "warn", success: "ok" };

export function NodePodsCard({ clusterId, name, counts }: { clusterId: string; name: string; counts?: { pods: number; finishedPods: number } }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.pods;
  const query = useQuery(nodePodsQuery(clusterId, name));
  const statusText = (p: PodItem) => (p.statusReason && s.reasons[p.statusReason]) || s.phases[p.phase] || p.phase;
  return (
    <Card
      title={s.title}
      aside={<span>{counts ? fill(counts.finishedPods > 0 ? s.asideFinished : s.aside, { count: counts.pods, finished: counts.finishedPods }) : ""}</span>}
      className="c8"
    >
      <QueryBlock signal="k8s" query={query} requireCluster isEmpty={(d) => d.length === 0} empty={s.empty}>
        {(pods) => (
          <Table
            label={s.title}
            columns={[
              { key: "pod", header: s.cols.pod, width: "minmax(170px,1.5fr)" },
              { key: "ns", header: s.cols.ns, width: "110px" },
              { key: "cpu", header: s.cols.cpu, width: "64px", align: "right" },
              { key: "memory", header: s.cols.memory, width: "minmax(120px,1fr)" },
              { key: "restarts", header: s.cols.restarts, width: "48px", align: "right" },
              { key: "status", header: s.cols.status, width: "minmax(110px,auto)", align: "right" },
            ]}
            rows={pods.map((p) => {
              const tone = LEVEL_TONE[p.statusLevel] ?? "";
              const mem = p.usage.memoryLimitPct;
              return {
                key: `${p.namespace}/${p.name}`,
                href: paths.resources("pod", { namespace: p.namespace, name: p.name }),
                cells: {
                  pod: (
                    <span className="nm">
                      <Dot tone={tone} />
                      <b>{p.name}</b>
                    </span>
                  ),
                  ns: <span className="mut2">{p.namespace}</span>,
                  cpu: <span className="num">{p.usage.cpuLimitPct === null ? p.cpuText : `${Math.round(p.usage.cpuLimitPct)}%`}</span>,
                  memory: mem === null ? <span className="mut2">{p.memoryText} · {s.noLimit}</span> : <MeterValue value={mem}>{Math.round(mem)}%</MeterValue>,
                  restarts: <span className={`num${p.restarts > 0 ? " hot" : ""}`}>{p.restarts}</span>,
                  status: <Tag tone={tone === "ok" ? "" : tone}>{statusText(p)}</Tag>,
                },
              };
            })}
          />
        )}
      </QueryBlock>
    </Card>
  );
}
