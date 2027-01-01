/**
 * 事件标题下面那一行（纯函数）：几点到几点、坏了多久、牵连谁。
 * 起止与多久都是后端给的那一份，与列表、经过、通知同一个数；中间好过又坏的写几次加起来多久
 */
import type { IncidentDetail } from "@/api/aiops";
import type { glanceZh } from "@/i18n/locales/ui-glance-zh";
import { subjectNameOf, type NameCopy } from "@/lib/incident/object-name";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { durationLabel, isActive, type DurationUnits } from "@/ui/incidents/format";

interface Texts {
  names: NameCopy;
  copy: (typeof glanceZh)["facts"];
  duration: DurationUnits;
  endUnknown: string;
}

/** 牵连的先写几个名字 */
const NAMED = 3;

export function factsOf(x: IncidentDetail, now: Date, t: Texts): { times: string[]; dragged: string } {
  return { times: timesOf(x, now, t), dragged: draggedOf(x, t.copy, t.names) };
}

function timesOf(x: IncidentDetail, now: Date, t: Texts): string[] {
  const c = t.copy;
  const at = (iso: string) => shortDateTime(iso, now);
  if (x.endUnknown) return [fill(t.endUnknown, { at: at(x.startedAt) })];
  const live = isActive(x.state) && !x.clearing;
  const d = durationLabel(x.activeSeconds, t.duration);
  if (x.episodes > 1) return [live ? fill(c.spanLive, { from: at(x.startedAt) }) : at(x.startedAt), fill(c.episodes, { n: x.episodes, d })];
  if (live || !x.endedAt) return [fill(c.spanLive, { from: at(x.startedAt) }), fill(c.lastedLive, { d })];
  const sameDay = new Date(x.startedAt).toDateString() === new Date(x.endedAt).toDateString();
  return [fill(c.span, { from: at(x.startedAt), to: sameDay ? at(x.endedAt).slice(-5) : at(x.endedAt) }), fill(c.lasted, { d })];
}

function draggedOf(x: Pick<IncidentDetail, "impacted" | "impacts">, c: Texts["copy"], named: NameCopy): string {
  const names = [...x.impacted.map((m) => subjectNameOf(m, named)), ...x.impacts.map((a) => a.name)].filter((n, i, all) => all.indexOf(n) === i);
  if (names.length === 0) return "";
  return fill(names.length > NAMED ? c.draggedMore : c.dragged, { names: names.slice(0, NAMED).join(c.listSep), n: names.length });
}
