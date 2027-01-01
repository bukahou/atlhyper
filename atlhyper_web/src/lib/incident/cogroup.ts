/**
 * 同一时刻一起出问题的一组写成话（纯函数）：组、代表、几起、窗口都是后端给的，这里只填模板。
 */
import { subjectNameOf, type NameCopy } from "@/lib/incident/object-name";
import type { IncidentCoGroup } from "@/types/incident-grouping";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { windowText } from "@/lib/format/time";
import { fillTemplate } from "./view-format";

export interface CoGroupTexts {
  title?: string;
  head: string;
  member: string;
  aside: string;
  /** 复盘页：这一起不是代表、复盘在代表那一起 */
  postmortem?: string;
  /** 同一组副本先后出同样的事：替换上面同名的几句 */
  replicas?: Partial<CoGroupTexts>;
  /** 节点不就绪或重启时出的事（代表是节点那一起）：替换上面同名的几句 */
  node?: Partial<CoGroupTexts>;
  /** 同一次发布带出的几起（{app}、{revision} 是哪一次发布）：替换上面同名的几句 */
  release?: Partial<CoGroupTexts>;
  /** 一个原因弄坏一片的几种（{shared} 是共同的那一处，见 sharedText）：替换上面同名的几句 */
  together?: Partial<CoGroupTexts> & { headShared: string; headUnlike: string; headUnlikeShared: string };
  entry?: Partial<CoGroupTexts>;
  dependency?: Partial<CoGroupTexts>;
}

/** 一处写成话（{name}）：名字带上命名空间，或后端说要写的地址（redis@cache.shop）；没有权限看主机名的写不带名字的那一句 */
export function placeText(place: { kind: string; name: string; namespace?: string; address?: string }, kinds: Record<string, string>): string {
  if (!place.name && kinds[`${place.kind}Hidden`]) return kinds[`${place.kind}Hidden`];
  const name = place.address ? `${place.name}@${place.address}` : place.namespace ? `${place.namespace}/${place.name}` : place.name;
  return kinds[place.kind] ? fillTemplate(kinds[place.kind], { name }) : name;
}

/** 共同的那一处写成话：都调用数据库 X、都在节点 X 上；没有的为空串 */
export function sharedText(shared: IncidentCoGroup["shared"], kinds: Record<string, string>): string {
  return shared ? placeText(shared, kinds) : "";
}

/** 按组的种类取文字：副本组用 replicas 里的几句，节点组用 node 里的几句，其余照旧 */
function textsFor(g: Pick<IncidentCoGroup, "kind"> & Partial<Pick<IncidentCoGroup, "shared" | "alike">>, texts: CoGroupTexts): CoGroupTexts {
  if (g.kind === "together" && texts.together) {
    const t = texts.together;
    const [plain, shared] = g.alike === false ? [t.headUnlike, t.headUnlikeShared] : [t.head ?? texts.head, t.headShared]; // 各处的毛病不一样时不说「多半是同一个原因」
    return { ...texts, ...t, head: g.shared ? shared : plain };
  }
  if (g.kind === "entry" && texts.entry) return { ...texts, ...texts.entry };
  if (g.kind === "dependency" && texts.dependency) return { ...texts, ...texts.dependency };
  if (g.kind === "replicas" && texts.replicas) return { ...texts, ...texts.replicas };
  if (g.kind === "node" && texts.node) return { ...texts, ...texts.node };
  if (g.kind === "release" && texts.release) return { ...texts, ...texts.release };
  return texts;
}

/** 模板里组的参数：几起、另外几起；同一次发布另带应用与提交号（后端给的） */
function groupParams(g: IncidentCoGroup, kinds: Record<string, string>): Record<string, string | number> {
  return { shared: sharedText(g.shared, kinds), n: g.size, others: g.size - 1, app: g.release?.app ?? "", revision: g.release?.revision ?? "" };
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
  kinds: Record<string, string> = {},
  names: NameCopy = { clusterLogs: "" },
): { head: string; aside: string; representative: { id: string; name: string } | null } {
  texts = textsFor(g, texts);
  const aside = fillTemplate(texts.aside, { window: windowText(g.windowSeconds, span) });
  if (g.representative) return { head: fillTemplate(texts.head, groupParams(g, kinds)), aside, representative: null };
  const rep = g.members.find((m) => m.incidentId === g.id);
  return { head: fillTemplate(texts.member, groupParams(g, kinds)), aside, representative: { id: g.id, name: (rep && subjectNameOf(rep, names)) || g.id } };
}

/** 时间线里 grouped 那一条（没有自动调查：调查在代表那一起）；组里几起读不到时不写数 */
export function groupedSkipText(skip: { groupSize?: number; groupIncidentId?: string; groupKind?: string }, texts: IncidentDetailTranslations): string {
  const t = texts.timelineInvestigationSkipped;
  if (skip.groupKind === "node") {
    return skip.groupSize ? fillTemplate(t.grouped_node, { others: skip.groupSize - 1 }) : t.grouped_node_unknown;
  }
  if (skip.groupKind === "together" || skip.groupKind === "entry" || skip.groupKind === "dependency") {
    return skip.groupSize ? fillTemplate(t[`grouped_${skip.groupKind}`], { others: skip.groupSize - 1 }) : t[`grouped_${skip.groupKind}_unknown`];
  }
  if (skip.groupKind === "release") {
    return skip.groupSize ? fillTemplate(t.grouped_release, { others: skip.groupSize - 1 }) : t.grouped_release_unknown;
  }
  if (skip.groupKind === "replicas") {
    return skip.groupSize ? fillTemplate(t.grouped_replicas, { others: skip.groupSize - 1 }) : t.grouped_replicas_unknown;
  }
  return skip.groupSize ? fillTemplate(t.grouped, { others: skip.groupSize - 1 }) : t.grouped_unknown;
}

/** 代表的结论之后又有组员加入：结论上方那一句（几起由后端给）；0 时为空串 */
export function staleConclusionText(n: number | undefined, template: string): string {
  return n && n > 0 ? fillTemplate(template, { n }) : "";
}

/** 复盘页那一句（这一起不是代表、复盘在代表那一起）：按组的种类（后端给的 groupKind） */
export function coGroupPostmortemText(kind: IncidentCoGroup["kind"] | "", texts: CoGroupTexts): string {
  return textsFor({ kind: kind || "simultaneous" }, texts).postmortem ?? texts.postmortem ?? "";
}
