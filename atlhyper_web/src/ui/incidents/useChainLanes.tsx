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
import { paths } from "@/ui/paths";
import { calledByText, laneNameText, linkedLaneText, localRootText } from "@/lib/incident/chain-linked";
import { delayLabel } from "./format";
import { memberHref } from "./links";

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/** showPeak：已回落的事件，有问题的几环右侧写最高到过多少（现在的值多半已经回到平时） */
export function useChainLanes(compact = false, showPeak = false): (chain: IncidentChain) => ChainChartLane[] {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const c = s.chain;
  const g = t.aiops.grouping;
  const toLane = (l: ChainLane, times: string[]): ChainChartLane => {
    // 拓扑归并带出来的行（源头、受影响、被连带、合成的「另有 N」）：角色与数由后端给，这里只取说法
    const linked = linkedLaneText(l, c.linked, g, clock);
    const local = l.role === "local_root" ? localRootText(c.linked) : null;
    // 对象已经不在集群里时名字不做成链接：点这一行只有「看这一环的证据」一种结果；合成的一行没有对象
    const href = l.entity.present !== false && !linked?.name ? memberHref(l.entity.kind, l.entity.namespace, l.entity.name, l.entity.host) : null;
    const unit = l.metric?.unit;
    const percent = unit === "percent";
    const delay = l.delayFromRootSeconds;
    const type = l.type === "more" ? "" : (s.subjectType[l.type] ?? l.type);
    const curve = l.status === "ok" && l.metric ? (c.metric[l.metric.key] ?? l.metric.key) : (c.reason[l.reason] ?? l.reason);
    const what = linked ? [l.metric ? curve : "", linked.what].filter(Boolean).join(" · ") : curve;
    const compactWhat = [type, what].filter(Boolean).join(" · ");
    const label = laneNameText(l, g) || (s.subjectType[l.entity.kind] ?? "");
    const name = linked?.name ?? (href ? <UiLink href={href}>{label}</UiLink> : label);
    const tag = linked?.tag ?? local?.tag ?? (l.role === "root" ? { text: c.root, tone: "crit" as const } : null);
    const root = tag && <Tag tone={tag.tone}>{tag.text}</Tag>;
    const format = (v: number) =>
      percent ? `${Math.round(v)}%` : unit === "bytes" ? formatBytes(v, 0) : unit === "count" ? String(Math.round(v)) : msText(v, t.ui.services.units);
    // 与源头的先后：源头自己 / 晚 X / 比源头早 X（起点比源头还早的照实写，不夹成 0）
    // 外部一行不是链上的一环（从外面看到的症状）：比源头早时写「从外面先发现」
    const before = l.type === "external" ? c.externalBefore : c.before;
    const relation =
      l.role === "root" ? c.root : local ? local.relation : delay == null ? "" : delay < 0 ? fill(before, { d: delayLabel(-delay, c.delay) }) : fill(c.after, { d: delayLabel(delay, c.delay) });
    const onsetText = l.onsetIndex != null && times[l.onsetIndex] ? fill(c.onsetAt, { time: clock(times[l.onsetIndex]) }) : "";
    const note = linked
      ? [linked.note, l.role === "linked_root" ? "" : relation].filter(Boolean).join(" · ")
      : l.note === "killed"
        ? c.killed
        : l.note === "onset"
          ? [onsetText, relation].filter(Boolean).join(" · ")
          : l.note === "unavailable"
            ? (c.reason[l.reason] ?? l.reason)
            : calledByText(l, c.calledBy, g) || c.noSignal;
    return {
      key: l.key,
      name: label,
      values: l.values,
      // 占用率以 100% 为顶；失败的比例按自己的高低画，不然 20% 看着像平的
      yMax: percent && !l.metric?.key.endsWith("error_rate") ? 100 : undefined,
      onsetIndex: l.onsetIndex,
      onsetLabel: relation,
      marks: l.marks.map((m) => {
        const label = c.mark[m.kind] ?? m.kind;
        return { index: m.index, label: m.count > 1 ? fill(c.markCount, { label, n: m.count }) : label };
      }),
      dim: l.role === "context" || l.role === "impacted_more" || l.role === "affected_more",
      format,
      left: compact ? (
        <>
          <b>
            {name} {root}
          </b>
          <small title={compactWhat}>{compactWhat}</small>
        </>
      ) : (
        <>
          <span className="row">
            {type && <span className="tag line">{type}</span>}
            {root}
          </span>
          <b>{name}</b>
          {/* 一行放不下时省略号截断（行高固定）：悬停看全文 */}
          <small title={what}>{what}</small>
        </>
      ),
      // 右侧：现在的值 + 一句说明（说明按后端给的码出字）
      right: (
        <>
          <strong>{showPeak && l.health === "problem" && l.peak ? fill(t.ui.incidentPage.side.peak, { v: format(l.peak.value) }) : l.current ? format(l.current.value) : "—"}</strong>
          <small>
            {note}
            {linked?.incidentId && (
              <>
                {note && " · "}
                <UiLink href={paths.incident(linked.incidentId)}>{c.linked.viewIncident}</UiLink>
              </>
            )}
          </small>
        </>
      ),
    };
  };
  return (chain) => chain.lanes.map((l) => toLane(l, chain.timestamps));
}
