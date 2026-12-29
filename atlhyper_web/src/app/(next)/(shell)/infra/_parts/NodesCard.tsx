"use client";

/**
 * 节点表：角色、CPU 与内存（最近 1 小时的曲线 + 当前值）、主磁盘、温度、网卡最近断过没有、Pod 数、状态标签。点一行进节点详情。
 * 某一类读数没采到（unavailable）时显示「—」，⛔ 不按零值显示。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { InfraSummary, NodeMetricsView } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { SparkValue } from "@/ui/charts/Sparkline";
import { Dot, MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { nicTag } from "@/ui/infra/nic-text";
import { paths } from "@/ui/paths";

const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" || tone === "ok" ? tone : "");

export function NodesCard({ query, summary }: { query: UseQueryResult<NodeMetricsView[]>; summary?: InfraSummary }) {
  const { t } = useI18n();
  const s = t.ui.infra.nodes;
  const { totalNodes: total = null, onlineNodes: online = null } = summary ?? {};
  // 不知道有几台时不写（「0 个在线」与「不知道」分得开）
  const aside = total === null || online === null ? "" : fill(online === total ? s.allOnline : s.someOffline, { total, online });
  return (
    <Card title={s.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(d) => d.length === 0} empty={summary?.nodeMetricsOverdue ? s.emptyUnheard : s.empty}>
        {(nodes) => (
          <Table
            label={s.title}
            columns={[
              { key: "node", header: s.cols.node, width: "minmax(120px,1fr)" },
              { key: "role", header: s.cols.role, width: "88px" },
              { key: "cpu", header: s.cols.cpu, width: "minmax(130px,1.3fr)" },
              { key: "memory", header: s.cols.memory, width: "minmax(130px,1.3fr)" },
              { key: "disk", header: s.cols.disk, width: "minmax(100px,1fr)" },
              { key: "temp", header: s.cols.temp, width: "64px", align: "right" },
              { key: "nic", header: s.cols.nic, width: "112px" },
              { key: "pods", header: s.cols.pods, width: "48px", align: "right" },
              { key: "status", header: s.cols.status, width: "minmax(90px,auto)", align: "right" },
            ]}
            rows={nodes.map((n) => {
              const missing = new Set(n.unavailable ?? []);
              const cpuNotYet = n.pending?.includes("cpu"); // 刚接上：CPU 要两次采样才算得出
              const disk = n.primaryDiskIndex === null ? null : n.disks[n.primaryDiskIndex];
              const tone = toneOf(n.status.tone);
              const nic = nicTag(n.nic, t.ui.infra.nic);
              const memTone = n.status.code === "memory_tight" ? tone : "";
              return {
                key: n.nodeName,
                href: paths.node(n.nodeName),
                cells: {
                  node: (
                    <span className="nm">
                      <Dot tone={tone} />
                      <b>{n.nodeName}</b>
                    </span>
                  ),
                  role: <span className="mut2">{s.roles[n.role] ?? s.noReading}</span>,
                  cpu: missing.has("cpu") ? s.noReading : cpuNotYet ? <span className="mut2">{s.notYet}</span> : <SparkValue values={n.series?.cpu ?? []}>{Math.round(n.cpu.usagePct)}%</SparkValue>,
                  memory: missing.has("memory") ? s.noReading : <SparkValue values={n.series?.memory ?? []} tone={memTone}>{Math.round(n.memory.usagePct)}%</SparkValue>,
                  disk: !disk || missing.has("disks") ? s.noReading : <MeterValue value={disk.usagePct} tone={n.status.code === "disk" ? tone : ""}>{Math.round(disk.usagePct)}%</MeterValue>,
                  temp: missing.has("temperature") ? s.noReading : <span className="num">{Math.round(n.temperature.cpuTempC)} °C</span>,
                  nic: nic.warn ? <Tag tone="warn">{nic.text}</Tag> : <span className="mut2">{nic.text}</span>,
                  pods: <span className="num">{n.pods}</span>,
                  status: <Tag tone={n.status.code === "ok" ? "" : tone}>{s.status[n.status.code] ?? n.status.code}</Tag>,
                },
              };
            })}
          />
        )}
      </QueryBlock>
    </Card>
  );
}
