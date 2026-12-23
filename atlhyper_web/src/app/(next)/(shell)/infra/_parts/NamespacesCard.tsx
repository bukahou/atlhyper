"use client";

/**
 * 按命名空间：每个命名空间的 Pod 数与当前用掉的 CPU / 内存占集群可分配的比例（排序由后端给）。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { InfraSummary } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { MeterValue } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function NamespacesCard({ query }: { query: UseQueryResult<InfraSummary> }) {
  const { t } = useI18n();
  const s = t.ui.infra.namespaces;
  return (
    <Card title={s.title} aside={<span>{s.aside}</span>} className="c12">
      <QueryBlock signal="k8s" query={query} requireCluster isEmpty={(d) => d.namespaces.length === 0} empty={s.empty}>
        {(d) => <NamespaceRows rows={d.namespaces} />}
      </QueryBlock>
    </Card>
  );
}

/** 列的宽度用不满整行，分左右两半；先列用得多的几个 */
const SHOWN = 12;

function NamespaceRows({ rows }: { rows: InfraSummary["namespaces"] }) {
  const { t } = useI18n();
  const s = t.ui.infra.namespaces;
  const usage = (v: number | null) => (v === null ? <span className="mut2">{s.noReading}</span> : <MeterValue value={v}>{v}%</MeterValue>);
  const { shown, more } = useFirstRows(rows, SHOWN);
  const half = Math.ceil(shown.length / 2);
  return (
    <>
      <div className="halves">
        {[shown.slice(0, half), shown.slice(half)].filter((part) => part.length > 0).map((part, i) => (
          <Table
            key={i}
            label={s.title}
            columns={[
              { key: "name", header: s.cols.name, width: "minmax(90px,1fr)" },
              { key: "pods", header: s.cols.pods, width: "40px", align: "right" },
              { key: "cpu", header: s.cols.cpu, width: "minmax(90px,1fr)" },
              { key: "memory", header: s.cols.memory, width: "minmax(90px,1fr)" },
            ]}
            rows={part.map((n) => ({
              key: n.name,
              cells: {
                name: <span className="mono">{n.name}</span>,
                pods: <span className="num">{n.pods}</span>,
                cpu: usage(n.cpuPct),
                memory: usage(n.memoryPct),
              },
            }))}
          />
        ))}
      </div>
      {more}
    </>
  );
}
