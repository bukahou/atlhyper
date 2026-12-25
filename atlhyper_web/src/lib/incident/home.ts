/**
 * 总览出事时那一块的字（纯函数）：标题里要标红的数、「怎么传开的」横着几步。判断、先后、起止都由后端给
 */
import type { IncidentChain } from "@/api/aiops";
import type { homeZh } from "@/i18n/locales/ui-home-zh";
import { fill } from "@/ui/format/template";
import { amountText, type IncidentWhat, type WhatCopy } from "./what";

type NowCopy = (typeof homeZh)["now"];

/** 标题拆成 [前, 数, 后]；标题里没有那个数时整句在前面 */
export function splitAmount(title: string, what: IncidentWhat | null | undefined, copy: WhatCopy): [string, string, string] {
  const n = what?.number;
  const amount = n && n.now !== null ? amountText(n.unit, n.now, copy) : "";
  const at = amount ? title.indexOf(amount) : -1;
  return at < 0 ? [title, "", ""] : [title.slice(0, at), amount, title.slice(at + amount.length)];
}

export interface HomeStep {
  tone: "acc" | "crit" | "warn" | "ok";
  when: string;
  title: string;
  sub: string;
}

interface StepTexts {
  copy: NowCopy["steps"];
  /** 几个名字之间的分隔 */
  listSep: string;
  at: (iso: string) => string;
  /** 一处画的是什么、最高多少 */
  sub: (row: IncidentChain["spread"]["rows"][number]) => string;
}

/** 有关的发布 → 源头 → 跟着坏的 → 没受影响的，最多四步；没有的那一步不写。fine 是正常的服务有几个（不知道为 null） */
export function homeSteps(spread: IncidentChain["spread"], fine: number | null, t: StepTexts): HomeStep[] {
  const c = t.copy;
  const steps: HomeStep[] = [];
  const release = spread.marks.find((m) => m.kind === "release");
  const source = spread.rows.find((r) => r.role === "source");
  const dragged = spread.rows.filter((r) => r.role !== "source");
  if (release) steps.push({ tone: "acc", when: t.at(release.at), title: fill(c.release, { name: release.name }), sub: "" });
  if (source) steps.push({ tone: "crit", when: fill(c.source, { at: t.at(source.from) }), title: fill(c.began, { name: source.name }), sub: t.sub(source) });
  if (dragged.length > 0) {
    const n = dragged.length + spread.more;
    steps.push({ tone: "warn", when: t.at(dragged[0].from), title: fill(n > 1 ? c.draggedMore : c.dragged, { name: dragged[0].name, n }), sub: t.sub(dragged[0]) });
  }
  const checked = spread.checked.length > 0 ? fill(c.checked, { names: spread.checked.slice(0, 3).map((x) => x.name).join(t.listSep) }) : "";
  if (fine !== null && fine > 0) steps.push({ tone: "ok", when: c.fine, title: fill(c.rest, { n: fine }), sub: checked });
  return steps;
}
