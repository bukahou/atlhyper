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
    // 对象已经不在集群里时名字不做成链接：点这一行只有「看这一环的证据」一种结果
    const href = l.entity.present !== false ? memberHref(l.entity.kind, l.entity.namespace, l.entity.name, l.entity.host) : null;
    const unit = l.metric?.unit;
    const percent = unit === "percent";
    const delay = l.delayFromRootSeconds;
    const type = s.subjectType[l.type] ?? l.type;
    const what = l.status === "ok" && l.metric ? (c.metric[l.metric.key] ?? l.metric.key) : (c.reason[l.reason] ?? l.reason);
    const name = href ? <UiLink href={href}>{l.entity.name}</UiLink> : l.entity.name;
    const root = l.role === "root" && <Tag tone="crit">{c.root}</Tag>;
    const format = (v: number) =>
      percent ? `${Math.round(v)}%` : unit === "bytes" ? formatBytes(v, 0) : unit === "count" ? String(Math.round(v)) : msText(v, t.ui.services.units);
    // 与源头的先后：源头自己 / 晚 X / 比源头早 X（起点比源头还早的照实写，不夹成 0）
    // 外部一行不是链上的一环（从外面看到的症状）：比源头早时写「从外面先发现」
    const before = l.type === "external" ? c.externalBefore : c.before;
    const relation =
      l.role === "root" ? c.root : delay == null ? "" : delay < 0 ? fill(before, { d: delayLabel(-delay, c.delay) }) : fill(c.after, { d: delayLabel(delay, c.delay) });
    const onsetText = l.onsetIndex != null && times[l.onsetIndex] ? fill(c.onsetAt, { time: clock(times[l.onsetIndex]) }) : "";
    const note =
      l.note === "killed"
        ? c.killed
        : l.note === "onset"
          ? [onsetText, relation].filter(Boolean).join(" · ")
          : l.note === "unavailable"
            ? (c.reason[l.reason] ?? l.reason)
            : l.type === "dependency" && l.via
              ? fill(c.calledBy, { via: l.via })
              : c.noSignal;
    return {
      key: l.key,
      name: l.entity.name,
      values: l.values,
      yMax: percent ? 100 : undefined,
      onsetIndex: l.onsetIndex,
      onsetLabel: relation,
      marks: l.marks.map((m) => {
        const label = c.mark[m.kind] ?? m.kind;
        return { index: m.index, label: m.count > 1 ? fill(c.markCount, { label, n: m.count }) : label };
      }),
      dim: l.role === "context",
      format,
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
      // 右侧：现在的值 + 一句说明（说明按后端给的码出字）
      right: (
        <>
          <strong>{l.current ? format(l.current.value) : "—"}</strong>
          <small>{note}</small>
        </>
      ),
    };
  };
  return (chain) => chain.lanes.map((l) => toLane(l, chain.timestamps));
}
