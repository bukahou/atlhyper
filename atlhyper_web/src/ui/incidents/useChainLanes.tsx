"use client";

/**
 * 故障链接口的一环 → 图上的一行：左列（类型、源头、名字可点、画的什么或取不到的原因）、右列（源头 / 晚多久、开始时刻）、
 * 起点旁的字、标记的说法、值的写法。事件详情与总览共用；compact 时左列收成一行名字 + 一行说明。
 */
import type { ChainLane, IncidentChain } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import type { ChainChartLane } from "@/ui/charts/ChainChart";
import { formatBytes } from "@/lib/format";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { delayLabel } from "./format";
import { memberHref } from "./links";

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

export function useChainLanes(compact = false): (chain: IncidentChain) => ChainChartLane[] {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const c = s.chain;
  const toLane = (l: ChainLane, times: string[]): ChainChartLane => {
    const href = memberHref(l.entity.kind, l.entity.namespace, l.entity.name);
    const unit = l.metric?.unit;
    const percent = unit === "percent";
    const delay = l.delayFromRootSeconds;
    const type = s.subjectType[l.type] ?? l.type;
    const what = l.status === "ok" && l.metric ? (c.metric[l.metric.key] ?? l.metric.key) : (c.reason[l.reason] ?? l.reason);
    const name = href ? <UiLink href={href}>{l.entity.name}</UiLink> : l.entity.name;
    const root = l.role === "root" && <Tag tone="crit">{c.root}</Tag>;
    return {
      key: l.key,
      name: l.entity.name,
      values: l.values,
      yMax: percent ? 100 : undefined,
      onsetIndex: l.onsetIndex,
      onsetLabel: l.role === "root" ? c.root : delay != null ? fill(c.after, { d: delayLabel(delay, c.delay) }) : "",
      marks: l.marks.map((m) => ({ index: m.index, label: c.mark[m.kind] ?? m.kind })),
      dim: l.role === "context",
      format: (v) => (percent ? `${Math.round(v)}%` : unit === "bytes" ? formatBytes(v, 0) : msText(v, t.ui.services.units)),
      left: compact ? (
        <>
          <b>
            {name} {root}
          </b>
          <small>
            {type} · {what}
          </small>
        </>
      ) : (
        <>
          <span className="row">
            <span className="tag line">{type}</span>
            {root}
          </span>
          <b>{name}</b>
          <small>{what}</small>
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
  return (chain) => chain.lanes.map((l) => toLane(l, chain.timestamps));
}
