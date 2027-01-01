/**
 * 总览出事时那一块的字（纯函数）：标题里要标红的数、「怎么传开的」横着几步。判断、先后、起止都由后端给
 */
import type { IncidentChain } from "@/api/aiops";
import type { homeZh } from "@/i18n/locales/ui-home-zh";
import { fill } from "@/lib/format/template";
import { amountText, type IncidentWhat, type WhatCopy } from "./what";

type NowCopy = (typeof homeZh)["now"];

/** 标题拆成 [前, 数, 后]；标题里没有那个数时整句在前面 */
export function splitAmount(title: string, what: IncidentWhat | null | undefined, copy: WhatCopy): [string, string, string] {
  const n = what?.number;
  const amount = n && n.now !== null ? amountText(n.unit, n.now, copy) : "";
  const at = amount ? title.indexOf(amount) : -1;
  return at < 0 ? [title, "", ""] : [title.slice(0, at), amount, title.slice(at + amount.length)];
}

/** 图右上角「现在」多少：曲线还坏着才写；已经回到平时的（事件还没关）不写，免得和图对不上 */
export function nowAmount(row: Pick<IncidentChain["spread"]["rows"][number], "shape" | "to">, what: IncidentWhat | null | undefined, copy: WhatCopy): string {
  const n = what?.number;
  return row.shape === "curve" && row.to === null && n && n.now !== null ? amountText(n.unit, n.now, copy) : "";
}

export interface HomeStep {
  tone: "acc" | "crit" | "warn" | "ok";
  when: string;
  title: string;
  sub: string;
}

interface StepTexts {
  copy: NowCopy["steps"];
  /** 一处是谁 */
  name: (row: IncidentChain["spread"]["rows"][number]) => string;
  /** 几个名字之间的分隔 */
  listSep: string;
  at: (iso: string) => string;
  /** 一处画的是什么、最高多少 */
  sub: (row: IncidentChain["spread"]["rows"][number]) => string;
}

/** 变坏之前最近的一次发布 → 源头（或一起坏的几处）→ 跟着坏的 → 没受影响的，最多四步；没有的那一步不写。fine 是正常的服务有几个（不知道为 null） */
export function homeSteps(spread: IncidentChain["spread"], fine: number | null, t: StepTexts): HomeStep[] {
  const c = t.copy;
  const steps: HomeStep[] = [];
  const source = spread.rows.find((r) => r.role === "source");
  // 变坏之后才有的发布不是起因，不排在源头前面
  const release = spread.marks.filter((m) => m.kind === "release" && (!source || Date.parse(m.at) <= Date.parse(source.from))).at(-1);
  const together = spread.rows.filter((r) => r.role === "together"); // 同一分钟一起坏的几处：源头还不知道，不挑一个写成源头
  const dragged = spread.rows.filter((r) => r.role === "dragged");
  if (release) steps.push({ tone: "acc", when: t.at(release.at), title: fill(c.release, { name: release.name }), sub: "" });
  if (source) steps.push({ tone: "crit", when: fill(c.source, { at: t.at(source.from) }), title: fill(c.began, { name: t.name(source) }), sub: t.sub(source) });
  if (together.length > 0) {
    steps.push({ tone: "crit", when: t.at(together[0].from), title: fill(c.together, { name: t.name(together[0]), n: together.length + spread.more }), sub: t.sub(together[0]) });
  }
  if (dragged.length > 0) {
    const n = dragged.length + (together.length > 0 ? 0 : spread.more);
    steps.push({ tone: "warn", when: t.at(dragged[0].from), title: fill(n > 1 ? c.draggedMore : c.dragged, { name: t.name(dragged[0]), n }), sub: t.sub(dragged[0]) });
  }
  const checked = spread.checked.length > 0 ? fill(c.checked, { names: spread.checked.slice(0, 3).map((x) => x.name).join(t.listSep) }) : "";
  if (fine !== null && fine > 0) steps.push({ tone: "ok", when: c.fine, title: fill(c.rest, { n: fine }), sub: checked });
  return steps;
}
