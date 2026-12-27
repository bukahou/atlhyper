/**
 * 故障链里拓扑归并带出来的行（源头、受影响的事件、被连带的对象、合成的「另有 N」）：哪些行、什么角色、怎么排、合掉几个都由后端定；
 * 这里只按角色取标签的说法与色调、按后端给的数填句子。
 */
import { objectName } from "@/lib/incident/object-name";
import type { ChainLane } from "@/api/aiops";
import type { IncidentGroupingTranslations } from "@/types/i18n-incident";
import type { IncidentAffected } from "@/types/incident-grouping";
import { affectedRowText, labelText } from "./affected";
import { fillTemplate } from "./view-format";

/** 故障链里这几行的说法（ui-incidents 的 chain.linked） */
export interface ChainLinkedTranslations {
  linkedRoot: string;
  linkedRootWhat: string;
  localRoot: string;
  impacted: string;
  impactedWhat: string;
  /** {n} */
  impactedMore: string;
  affected: string;
  affectedWhat: string;
  /** {n} */
  affectedMore: string;
  /** {time} */
  startedAt: string;
  /** {time}：受影响那一起没存下信号，写开立时刻并说明先后按两起的开立时刻比 */
  openedAt: string;
  /** {time} */
  firstSeen: string;
  viewIncident: string;
}

/** 一行的标签与左右两句；不是这几种角色时为 null（照原来的画法） */
export interface LinkedLaneText {
  tag: { text: string; tone: "crit" | "warn" | "acc" } | null;
  /** 合成的一行没有对象：名字一栏写这一句 */
  name: string | null;
  what: string;
  note: string;
  /** 那一起事件（源头、受影响的）的事件号：右侧给「看那一起」 */
  incidentId: string | null;
}

/** 本事件原本的源头一环在组员页上改叫「这一起的起点」：标签与右侧的说法 */
export function localRootText(c: ChainLinkedTranslations) {
  return { tag: { text: c.localRoot, tone: "warn" as const }, relation: c.localRoot };
}

export function linkedLaneText(l: ChainLane, c: ChainLinkedTranslations, g: IncidentGroupingTranslations, clock: (iso: string) => string): LinkedLaneText | null {
  const x = l.linked;
  if (!x) return null;
  const started = x.startedAt ? clock(x.startedAt) : "";
  switch (l.role) {
    case "linked_root":
      return { tag: { text: c.linkedRoot, tone: "crit" }, name: null, what: c.linkedRootWhat, note: started && fillTemplate(c.startedAt, { time: started }), incidentId: x.incidentId || null };
    case "impacted": {
      // 那一起没存下信号时，开始写的是开立时刻、先后按两起的开立时刻比（后端标在 comparedBy）
      const at = x.comparedBy === "opening" ? c.openedAt : c.startedAt;
      return { tag: { text: c.impacted, tone: "warn" }, name: null, what: c.impactedWhat, note: started && fillTemplate(at, { time: started }), incidentId: x.incidentId || null };
    }
    case "impacted_more":
      return { tag: null, name: fillTemplate(c.impactedMore, { n: x.more }), what: "", note: "", incidentId: null };
    case "affected_more":
      return { tag: null, name: fillTemplate(c.affectedMore, { n: x.more }), what: "", note: "", incidentId: null };
    case "affected": {
      // 与详情「被连带」一栏同一套说法（码没见过时原样显示）
      const affected = { entityKey: l.entity.key, name: l.entity.name, environment: l.entity.environment ?? "", kind: l.type, via: x.via, viaName: x.viaName, viaEnvironment: x.viaEnvironment, edge: x.edge, source: x.source, failedCalls: x.failedCalls ?? 0, peakErrorPct: x.peakErrorPct, firstSeen: x.startedAt ?? "", lastSeen: x.startedAt ?? "" };
      const row = affectedRowText(affected as IncidentAffected, g);
      const parts = [row.failed, row.peak, started && fillTemplate(c.firstSeen, { time: started })].filter(Boolean);
      return { tag: { text: c.affected, tone: "acc" }, name: null, what: `${c.affectedWhat} · ${row.via}`, note: parts.join(" · "), incidentId: null };
    }
  }
  return null;
}

/** 一行显示用的名字：后端给的名字与环境（页面不拆实体键）；没报环境、或对话里存下的旧图没有环境时只有名字。没有自己名字的为空串，调用方写类型 */
export function laneNameText(l: ChainLane, g: IncidentGroupingTranslations): string {
  return labelText(objectName(l.entity.kind, l.entity.name, { clusterLogs: "" }), l.entity.environment ?? "", g);
}

/** 依赖行右侧「被 X 调用」：X 按后端给的显示名与环境；不是依赖行或后端没给显示名时为空串 */
export function calledByText(l: ChainLane, calledBy: string, g: IncidentGroupingTranslations): string {
  if (l.type !== "dependency" || !l.viaName) return "";
  return fillTemplate(calledBy, { via: labelText(l.viaName, l.viaEnvironment ?? "", g) });
}
