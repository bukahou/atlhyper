/**
 * 同一时刻一起出问题的一组写成话（纯函数）：组、代表、几起、窗口都是后端给的，这里只填模板。
 */
import type { IncidentCoGroup } from "@/types/incident-grouping";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { windowText } from "@/ui/format/time";
import { fillTemplate } from "./view-format";

export interface CoGroupTexts {
  title?: string;
  head: string;
  member: string;
  aside: string;
  fold: string;
  /** 复盘页：这一起不是代表、复盘在代表那一起 */
  postmortem?: string;
  /** 同一组副本先后出同样的事：替换上面同名的几句 */
  replicas?: Partial<CoGroupTexts>;
  /** 节点不就绪或重启时出的事（代表是节点那一起）：替换上面同名的几句 */
  node?: Partial<CoGroupTexts>;
  /** 同一次发布带出的几起（{app}、{revision} 是哪一次发布）：替换上面同名的几句 */
  release?: Partial<CoGroupTexts>;
}

/** 按组的种类取文字：副本组用 replicas 里的几句，节点组用 node 里的几句，其余照旧 */
function textsFor(g: Pick<IncidentCoGroup, "kind">, texts: CoGroupTexts): CoGroupTexts {
  if (g.kind === "replicas" && texts.replicas) return { ...texts, ...texts.replicas };
  if (g.kind === "node" && texts.node) return { ...texts, ...texts.node };
  if (g.kind === "release" && texts.release) return { ...texts, ...texts.release };
  return texts;
}

/** 模板里组的参数：几起、另外几起；同一次发布另带应用与提交号（后端给的） */
function groupParams(g: IncidentCoGroup): Record<string, string | number> {
  return { n: g.size, others: g.size - 1, app: g.release?.app ?? "", revision: g.release?.revision ?? "" };
}

/** 事件页那一块的标题（按组的种类） */
export function coGroupTitle(g: IncidentCoGroup, texts: CoGroupTexts): string {
  return textsFor(g, texts).title ?? "";
}

/** 事件页那一块：第一句（代表 / 组员各一种）、右上角的说明；组员时带上代表（名字与编号，页面做成链接） */
export function coGroupLines(
  g: IncidentCoGroup,
  texts: CoGroupTexts,
  span: { minutes: string; hours: string; days: string },
): { head: string; aside: string; representative: { id: string; name: string } | null } {
  texts = textsFor(g, texts);
  const aside = fillTemplate(texts.aside, { window: windowText(g.windowSeconds, span) });
  if (g.representative) return { head: fillTemplate(texts.head, groupParams(g)), aside, representative: null };
  const rep = g.members.find((m) => m.incidentId === g.id);
  return { head: fillTemplate(texts.member, groupParams(g)), aside, representative: { id: g.id, name: rep?.subjectName || rep?.subject || g.id } };
}

/** 时间线里 grouped 那一条（没有自动调查：调查在代表那一起）；组里几起读不到时不写数 */
export function groupedSkipText(skip: { groupSize?: number; groupIncidentId?: string; groupKind?: string }, texts: IncidentDetailTranslations): string {
  const t = texts.timelineInvestigationSkipped;
  if (skip.groupKind === "node") {
    return skip.groupSize ? fillTemplate(t.grouped_node, { others: skip.groupSize - 1 }) : t.grouped_node_unknown;
  }
  if (skip.groupKind === "release") {
    return skip.groupSize ? fillTemplate(t.grouped_release, { others: skip.groupSize - 1 }) : t.grouped_release_unknown;
  }
  if (skip.groupKind === "replicas") {
    return skip.groupSize ? fillTemplate(t.grouped_replicas, { others: skip.groupSize - 1 }) : t.grouped_replicas_unknown;
  }
  return skip.groupSize ? fillTemplate(t.grouped, { others: skip.groupSize - 1 }) : t.grouped_unknown;
}

/** 列表里代表那一行下面的一句：另有 N−1 起同时发生；不是代表或不在组里为空串 */
export function listFoldText(g: IncidentCoGroup | null | undefined, texts: CoGroupTexts): string {
  if (!g || !g.representative || g.size < 2) return "";
  return fillTemplate(textsFor(g, texts).fold, groupParams(g));
}

/** 代表的结论之后又有组员加入：结论上方那一句（几起由后端给）；0 时为空串 */
export function staleConclusionText(n: number | undefined, template: string): string {
  return n && n > 0 ? fillTemplate(template, { n }) : "";
}

/** 复盘页那一句（这一起不是代表、复盘在代表那一起）：按组的种类（后端给的 groupKind） */
export function coGroupPostmortemText(kind: IncidentCoGroup["kind"] | "", texts: CoGroupTexts): string {
  return textsFor({ kind: kind || "simultaneous" }, texts).postmortem ?? texts.postmortem ?? "";
}
