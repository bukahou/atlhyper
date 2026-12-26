/**
 * 事件标题下面那一行（纯函数）：几点到几点、坏了多久、牵连谁。
 * 起止优先用真的坏着的那一段（故障链给）；中间好过又坏的写几次加起来多久；都没有时用事件记下的
 */
import type { IncidentChain, IncidentDetail } from "@/api/aiops";
import type { glanceZh } from "@/i18n/locales/ui-glance-zh";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { durationLabel, isActive, type DurationUnits } from "@/ui/incidents/format";

interface Texts {
  copy: (typeof glanceZh)["facts"];
  duration: DurationUnits;
  endUnknown: string;
}

/** 牵连的先写几个名字 */
const NAMED = 3;

export function factsOf(x: IncidentDetail, chain: Pick<IncidentChain, "spread"> | undefined, chainPending: boolean, now: Date, t: Texts): { times: string[]; dragged: string } {
  return { times: timesOf(x, chain, chainPending, now, t), dragged: draggedOf(x, t.copy) };
}

/** 这一起真的坏着的起止：故障链给了就用它，页面上各处说的是同一段；中间好过又坏的、没取到的用事件记下的。还没好的没有结束，曲线暂时回到平时也不算 */
export function ownSpan(x: Pick<IncidentDetail, "startedAt" | "activeSeconds" | "episodes" | "state" | "clearing">, chain: Pick<IncidentChain, "spread"> | undefined): { from: string; to: string | null } {
  const source = x.episodes > 1 ? undefined : chain?.spread.rows.find((r) => r.role === "source");
  const live = isActive(x.state) && !x.clearing;
  if (source) return { from: source.from, to: live ? null : source.to };
  return { from: x.startedAt, to: live ? null : new Date(Date.parse(x.startedAt) + x.activeSeconds * 1000).toISOString() };
}

/** 来龙去脉的几个时刻里，开始与好了换成同一段的起止 */
export function momentsWithSpan(moments: IncidentDetail["moments"], span: { from: string; to: string | null }, episodes: number): NonNullable<IncidentDetail["moments"]> {
  return (moments ?? []).map((m) => (episodes > 1 ? m : m.kind === "started" ? { ...m, at: span.from } : m.kind === "recovered" && span.to ? { ...m, at: span.to } : m));
}

function timesOf(x: IncidentDetail, chain: Pick<IncidentChain, "spread"> | undefined, pending: boolean, now: Date, t: Texts): string[] {
  const c = t.copy;
  const at = (iso: string) => shortDateTime(iso, now);
  if (x.endUnknown) return [fill(t.endUnknown, { at: at(x.startedAt) })];
  const live = isActive(x.state) && !x.clearing;
  if (x.episodes > 1) return [live ? fill(c.spanLive, { from: at(x.startedAt) }) : at(x.startedAt), fill(c.episodes, { n: x.episodes, d: durationLabel(x.activeSeconds, t.duration) })];
  // 真的坏着的那一段还没取到：先只写开始，不先写一个等会儿会变的结束
  if (!chain && pending) return [at(x.startedAt)];
  const { from, to } = ownSpan(x, chain);
  const start = Date.parse(from);
  if (!to) return [fill(c.spanLive, { from: at(from) }), fill(c.lastedLive, { d: durationLabel((now.getTime() - start) / 1000, t.duration) })];
  const sameDay = new Date(from).toDateString() === new Date(to).toDateString();
  return [fill(c.span, { from: at(from), to: sameDay ? at(to).slice(-5) : at(to) }), fill(c.lasted, { d: durationLabel((Date.parse(to) - start) / 1000, t.duration) })];
}

function draggedOf(x: Pick<IncidentDetail, "impacted" | "impacts">, c: Texts["copy"]): string {
  const names = [...x.impacted.map((m) => m.subjectName || m.subject), ...x.impacts.map((a) => a.name)].filter((n, i, all) => all.indexOf(n) === i);
  if (names.length === 0) return "";
  return fill(names.length > NAMED ? c.draggedMore : c.dragged, { names: names.slice(0, NAMED).join(c.listSep), n: names.length });
}
