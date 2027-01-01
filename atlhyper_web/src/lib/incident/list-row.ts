/**
 * 事件列表的一行写成话（纯函数）：什么时候、出了什么事、为什么、坏了多久。判断与数都由后端给
 */
import { subjectNameOf } from "@/lib/incident/object-name";
import type { Incident } from "@/api/aiops";
import type { PlannedRepeat } from "@/api/incident-list";
import type { incidentListZh } from "@/i18n/locales/ui-incident-list-zh";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { durationLabel, type DurationUnits } from "@/ui/incidents/format";
import { placeText, sharedText } from "./cogroup";
import { sayWhat, type IncidentWhat, type WhatTexts } from "./what";

export type ListCopy = typeof incidentListZh;

/** 牵连的先写几个名字 */
const NAMED = 3;

/** 今天的写「今天 11:42」，别的写「12-22 11:42」 */
export function whenText(iso: string, now: Date, copy: ListCopy): string {
  const text = shortDateTime(iso, now);
  return new Date(iso).toDateString() === now.toDateString() ? fill(copy.today, { time: text.slice(-5) }) : text;
}

/** 谁：从外面打不开的写域名，全集群的错误日志写全集群，其余写主体名 */
export function whoOf(x: { subjectName?: string; subject: string; subjectType: string; what?: IncidentWhat | null }, copy: WhatTexts["copy"]): string {
  if (x.what?.host) return x.what.host;
  if (x.subjectType === "logs") return copy.wholeCluster;
  return x.subjectName || x.subject;
}

/** 好几个列在一起时谁是谁：有网址写网址，没有的带上命名空间（不同命名空间里常有同名的） */
export function memberName(x: { subjectName?: string; subjectNamespace?: string; subject: string; subjectType: string; what?: IncidentWhat | null }, copy: WhatTexts["copy"]): string {
  const name = whoOf(x, copy);
  const namespace = x.subjectNamespace && !x.subjectNamespace.startsWith("_") ? x.subjectNamespace : "";
  return x.what?.host || x.subjectType === "logs" || !namespace ? name : `${namespace}/${name}`;
}

export interface RowText {
  title: string;
  notes: string[];
}

/** 一起，或合成一行的几起：标题与下面那一行小字 */
export function rowText(x: Incident, live: boolean, t: WhatTexts): RowText {
  const c = t.copy;
  const said = sayWhat(x.what, whoOf(x, c), live, t);
  const g = x.coGroup;
  const dragged = [blamedText(x.blamed, c), draggedText(x.impacted ?? [], c)].filter(Boolean).join(c.sep);
  if (!g || !g.representative || g.size < 2) return { title: said.title, notes: [...said.notes, dragged].filter(Boolean) };
  const site = g.kind === "simultaneous" && x.what?.kind === "unreachable";
  const template = c.group[g.kind === "simultaneous" && !site ? "simultaneousOther" : (g.kind ?? "simultaneous")];
  const shared = sharedText(g.shared, c.shared);
  const oneCause = g.kind === "together" || g.kind === "dependency";
  const title = fill(template, { n: (oneCause && g.apps) || g.size, title: said.title, clause: said.clauses[0] ?? "", shared });
  const left = leftText(g, live, c);
  if (g.kind === "together") {
    const [plain, withShared] = g.alike === false ? [c.unlikeUnknown, c.unlikeShared] : [c.togetherUnknown, c.togetherShared];
    return { title, notes: [shared ? fill(withShared, { shared }) : plain, left].filter(Boolean) };
  }
  if (g.kind === "entry" || g.kind === "dependency") return { title, notes: [left].filter(Boolean) };
  return { title, notes: site || g.kind === "release" ? [dragged, left].filter(Boolean) : [...said.notes, dragged, left].filter(Boolean) };
}

/** 代表那一起已经好了，里面还有没跟着好的：几个、是谁 */
function leftText(g: NonNullable<Incident["coGroup"]>, live: boolean, c: WhatTexts["copy"]): string {
  if (live || !g.ongoing) return "";
  const names = g.members.filter((m) => m.state === "warning" || m.state === "incident").slice(0, NAMED).map((m) => whoOf(m, c)).join(c.listSep);
  return fill(c.left, { n: g.ongoing, names });
}

/** 多出来的时间或失败大半花在哪一个数据库、集群外面的地址上；看不出为空串 */
export function blamedText(b: Incident["blamed"], c: WhatTexts["copy"]): string {
  if (!b) return "";
  return fill(b.failing ? c.blamedFailing : c.blamedSlow, { where: placeText(b, c.blamedAt) });
}

function draggedText(list: { subject: string; subjectType: string; subjectName?: string }[], c: WhatTexts["copy"]): string {
  if (list.length === 0) return "";
  const names = list.slice(0, NAMED).map((m) => subjectNameOf(m, c)).join(c.listSep);
  return fill(list.length > NAMED ? c.draggedMore : c.dragged, { names, n: list.length });
}

/** 为什么那一格：第一行，与没查清时还差什么；dim 是没有结论的 */
export function causeText(x: Pick<Incident, "cause">, hidden: boolean, planned: boolean, copy: ListCopy): { text: string; gap: string; dim: boolean } {
  const c = copy.cause;
  if (planned) return { text: c.planned, gap: "", dim: true };
  const cause = x.cause;
  if (!cause) return { text: "", gap: "", dim: true };
  if (hidden) return { text: c.state[cause.state] ?? "", gap: "", dim: true };
  switch (cause.state) {
    case "found":
      return { text: cause.statement, gap: "", dim: false };
    case "partial":
      return { text: cause.statement, gap: cause.gap && fill(c.gap, { s: cause.gap }), dim: false };
    case "unclear":
      // 先说最可能的，再说还差什么；连最可能的都说不出时只写还差什么
      if (cause.statement) return { text: fill(c.likely, { s: cause.statement }), gap: cause.gap && fill(c.gap, { s: cause.gap }), dim: true };
      return { text: cause.gap ? fill(c.unclear, { s: cause.gap }) : c.state.unclear, gap: "", dim: true };
    case "quick":
      return { text: cause.statement ? fill(c.quick, { s: cause.statement }) : c.quickOnly, gap: "", dim: true };
    case "quick_unclear":
      return { text: c.quickUnclear, gap: "", dim: true };
  }
  return { text: c[cause.state], gap: "", dim: true };
}

export interface FoldMember {
  id: string;
  who: string;
  what: string;
  when: string;
}

/** 合成一行的几起，点开逐条列：谁、怎么了、比源头晚多久；最早的在前 */
export function foldMembers(x: Incident, t: WhatTexts, copy: ListCopy, u: DurationUnits): FoldMember[] {
  const others = [...(x.coGroup?.representative ? x.coGroup.members : []), ...(x.impacted ?? [])];
  const seen = new Set<string>();
  const list = others.filter((m) => m.incidentId !== x.id && !seen.has(m.incidentId) && !!seen.add(m.incidentId));
  if (list.length === 0) return [];
  const start = Date.parse(x.startedAt);
  const row = (m: { incidentId: string; subject: string; subjectName?: string; subjectNamespace?: string; subjectType: string; startedAt?: string; what?: IncidentWhat | null }, source: boolean): FoldMember => {
    const said = sayWhat(m.what, whoOf(m, t.copy), false, t);
    const late = m.startedAt ? Math.round((Date.parse(m.startedAt) - start) / 1000) : 0;
    const when = source ? copy.source : !m.startedAt ? "" : late > 0 ? fill(copy.after, { d: durationLabel(late, u) }) : copy.same;
    return { id: m.incidentId, who: memberName(m, t.copy), what: said.clauses.slice(0, 2).join(t.copy.sep), when };
  };
  const isSource = (x.impacted ?? []).length > 0 || x.coGroup?.kind === "entry"; // 共同的入口由那个组件代表，它就是源头
  const self = row({ ...x, incidentId: x.id }, isSource);
  return [{ ...self, when: isSource ? copy.source : "" }, ...list.sort((a, b) => Date.parse(a.startedAt ?? "") - Date.parse(b.startedAt ?? "") || 0).map((m) => row(m, false))];
}

/** 计划内的中断收成的一行 */
export function plannedRow(p: PlannedRepeat, days: number, copy: ListCopy, u: DurationUnits, at: (iso: string) => string): { when: string; title: string; note: string; lasted: string } {
  const c = copy.planned;
  const d = p.typicalSeconds === null ? "" : durationLabel(p.typicalSeconds, u);
  const kind = p.expected.kind;
  const name = p.expected.label;
  const title = kind === "window" && p.expected.labelHidden ? c.windowHidden : fill(d && p.times > 1 ? c[kind] : c[`${kind}Plain`], { name, d });
  const last = fill(p.objects > 1 ? c.lastObjects : c.last, { at: at(p.lastAt), n: p.objects });
  return { when: fill(c.times, { days, n: p.times }), title, note: [last, p.ongoing > 0 && fill(c.ongoing, { n: p.ongoing })].filter(Boolean).join(" · "), lasted: d && fill(c.each, { d }) };
}

/** 只看反复出现的时：这个对象的这种事一共几次、上一次是什么时候 */
export function repeatText(repeat: Incident["repeat"], days: number, copy: ListCopy, when: (iso: string) => string): string {
  if (!repeat) return "";
  return fill(repeat.previousAt ? copy.repeat : copy.repeatOne, { days, n: repeat.times, at: repeat.previousAt ? when(repeat.previousAt) : "" });
}
