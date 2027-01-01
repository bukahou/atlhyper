"use client";

/**
 * 这个节点上的 Pod：CPU、内存各分「用量」「占上限」两列，四列都能点表头排序（后端排，从高到低，没有值的在最后）。
 * 没有值的格子一律留空。已结束的 Pod（后端单独一组）默认折叠成一行。
 * 状态文字按后端给的原因代码与阶段出中日文。个数取节点详情给的（没结束的 / 已结束的，与节点表同一口径）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { NodePodRow, NodePodSort } from "@/api/pod";
import { useI18n } from "@/i18n/context";
import { nodePodsQuery } from "@/queries/infra";
import { capitalized, fill } from "@/lib/format/template";
import type { Tone } from "@/types/tone";
import { Btn, Dot, MeterValue, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { SortHeader } from "@/ui/primitives/SortHeader";
import { Table, type Row } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { CollectedBody, collectionEmpty, useCollectionView } from "@/ui/states/Collection";
import { paths } from "@/lib/paths";

const LEVEL_TONE: Record<string, Tone> = { error: "crit", warning: "warn", success: "ok" };
const SORT_COL: Record<NodePodSort, "cpu" | "cpuPct" | "memory" | "memoryPct"> = { cpu: "cpu", cpu_pct: "cpuPct", memory: "memory", memory_pct: "memoryPct" };

export function NodePodsCard({ clusterId, name, counts }: { clusterId: string; name: string; counts?: { pods: number; finishedPods: number } }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.pods;
  const [sort, setSort] = useState<NodePodSort>("memory");
  const [showFinished, setShowFinished] = useState(false);
  const query = useQuery(nodePodsQuery(clusterId, name, sort));
  const view = useCollectionView(query.data?.collection);
  const statusText = (p: NodePodRow) => capitalized((p.statusReason && s.reasons[p.statusReason]) || s.phases[p.phase] || p.phase);
  const head = (key: NodePodSort) => ({ label: s.cols[SORT_COL[key]], header: <SortHeader label={s.cols[SORT_COL[key]]} sortKey={key} current={sort} onSort={setSort} hint={s.sortHint} /> });
  const pct = (v: number | null) => (v === null ? null : <MeterValue value={v}>{Math.round(v)}%</MeterValue>);
  const row = (p: NodePodRow): Row => {
    const tone = LEVEL_TONE[p.statusLevel] ?? "";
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
        cpu: <span className="num">{p.cpu.text}</span>,
        cpuPct: pct(p.cpu.limitPct),
        memory: <span className="num">{p.memory.text}</span>,
        memoryPct: pct(p.memory.limitPct),
        restarts: <span className={`num${p.restarts > 0 ? " hot" : ""}`}>{p.restarts}</span>,
        status: <Tag tone={tone === "ok" ? "" : tone}>{statusText(p)}</Tag>,
      },
    };
  };
  const sortLabel = s.cols[SORT_COL[sort]];
  return (
    <Card
      title={s.title}
      aside={<span>{counts ? fill(counts.finishedPods > 0 ? s.asideFinished : s.aside, { count: counts.pods, finished: counts.finishedPods, sort: sortLabel }) : ""}</span>}
      className="c8"
    >
      {/* 整份快照旧了也在 collection 里（agent_silent），不再另挂 K8s 新鲜度 */}
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.pods.length + d.finished.length === 0} empty={collectionEmpty(view, s.empty, t.ui.states.collection.emptyWithNote)}>
        {(d) => (
          <CollectedBody view={view}>
            <Table
              dense
              label={s.title}
              columns={[
                { key: "pod", header: s.cols.pod, width: "minmax(130px,1.5fr)" },
                { key: "ns", header: s.cols.ns, width: "minmax(76px,.6fr)" },
                { key: "cpu", ...head("cpu"), width: "64px", align: "right" },
                { key: "cpuPct", ...head("cpu_pct"), width: "minmax(80px,.6fr)" },
                { key: "memory", ...head("memory"), width: "88px", align: "right" },
                { key: "memoryPct", ...head("memory_pct"), width: "minmax(80px,.6fr)" },
                { key: "restarts", header: s.cols.restarts, width: "36px", align: "right" },
                { key: "status", header: s.cols.status, width: "minmax(76px,.9fr)", align: "right", wrap: true },
              ]}
              rows={[...d.pods.map(row), ...(showFinished ? d.finished.map(row) : [])]}
            />
            <div className="card-bd">
              {d.finished.length > 0 && (
                <Btn small onClick={() => setShowFinished((v) => !v)}>
                  {showFinished ? s.finishedHide : fill(s.finishedShow, { n: d.finished.length })}
                </Btn>
              )}
              <p className="sm mut2">{s.limitNote}</p>
            </div>
          </CollectedBody>
        )}
      </QueryBlock>
    </Card>
  );
}
