"use client";

/**
 * 故障链卡片：事件成员一环一行（服务 → Pod → 节点），共用时间轴。曲线、起点、比源头晚多久、取不到曲线的原因都由后端给。
 */
import { useQuery } from "@tanstack/react-query";
import type { ChainLane } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { ChainChart, type ChainChartLane } from "@/ui/charts/ChainChart";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { delayLabel } from "@/ui/incidents/format";
import { memberHref } from "@/ui/incidents/links";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

export function IncidentChainCard({ id }: { id: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const c = s.chain;
  const query = useQuery(incidentChainQuery(id));
  const aside = query.data?.propagationSeconds != null ? fill(c.propagation, { d: delayLabel(query.data.propagationSeconds, c.delay) }) : c.sub;

  const toLane = (l: ChainLane, times: string[]): ChainChartLane => {
    const href = memberHref(l.entity.kind, l.entity.namespace, l.entity.name);
    const percent = l.metric?.unit === "percent";
    const delay = l.delayFromRootSeconds;
    return {
      key: l.key,
      name: l.entity.name,
      values: l.values,
      yMax: percent ? 100 : undefined,
      onsetIndex: l.onsetIndex,
      onsetLabel: l.role === "root" ? c.root : delay != null ? fill(c.after, { d: delayLabel(delay, c.delay) }) : "",
      marks: l.marks.map((m) => ({ index: m.index, label: c.mark[m.kind] ?? m.kind })),
      dim: l.role === "context",
      format: (v) => (percent ? `${Math.round(v)}%` : msText(v, t.ui.services.units)),
      left: (
        <>
          <span className="row">
            <span className="tag line">{s.subjectType[l.type] ?? l.type}</span>
            {l.role === "root" && <Tag tone="crit">{c.root}</Tag>}
          </span>
          <b>{href ? <UiLink href={href}>{l.entity.name}</UiLink> : l.entity.name}</b>
          <small>{l.status === "ok" && l.metric ? (c.metric[l.metric.key] ?? l.metric.key) : (c.reason[l.reason] ?? l.reason)}</small>
        </>
      ),
      right: (
        <>
          <strong>{l.role === "root" ? c.root : delay != null ? fill(c.after, { d: delayLabel(delay, c.delay) }) : "—"}</strong>
          <small>{l.onsetIndex != null && times[l.onsetIndex] ? fill(c.onsetAt, { time: clock(times[l.onsetIndex]) }) : c.noSignal}</small>
        </>
      ),
    };
  };

  return (
    <Card title={c.title} aside={<span>{aside}</span>} className="c12">
      <QueryBlock query={query} isEmpty={(x) => x.lanes.length === 0} empty={c.empty}>
        {(x) => (
          <>
            <ChainChart lanes={x.lanes.map((l) => toLane(l, x.timestamps))} times={x.timestamps} label={c.title} />
            <div className="chain-ft">
              <span className="legend">
                <span><i className="crit" />{c.legend.onset}</span>
                <span><i className="dash" />{c.legend.prop}</span>
                <span>▼ {c.legend.mark}</span>
              </span>
            </div>
          </>
        )}
      </QueryBlock>
    </Card>
  );
}
