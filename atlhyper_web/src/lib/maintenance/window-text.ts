/**
 * 维护时段怎么写成人话（纯函数）：什么时候、这一次或下一次、盖住哪些对象、最上面那条「现在在不在时段里」。
 * 状态、这一次与下一次的起止、列表的先后都由后端给，这里只换成看得懂的句子；时刻按时段的时区写，看的人在别的时区时再写一遍他那边的。
 */
import type { MaintenanceWindow } from "@/api/maintenance";
import type { maintenanceZh } from "@/i18n/locales/ui-maintenance-zh";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { durationLabel, type DurationUnits } from "@/lib/incident/format";
import { knowsTimeZone, zonedMoment } from "./zoned-time";

export type MaintenanceCopy = typeof maintenanceZh;

/** 看的人：设备的时区与现在 */
export interface Viewer {
  viewer: string;
  now: Date;
}

/** 一周从周一排起 */
export const WEEK = [1, 2, 3, 4, 5, 6, 0];
const DAY_MINUTES = 24 * 60;

/** 「12-28（周一）07:00」：不是今年的带上年份 */
export function dayText(at: Date, zone: string, now: Date, copy: MaintenanceCopy): string {
  const m = zonedMoment(at, zone);
  const date = m.year === zonedMoment(now, zone).year ? m.date : `${m.year}-${m.date}`;
  return fill(copy.schedule.day, { date, weekday: copy.weekday.paren[m.weekday], time: m.time });
}

/** 「12-28（周一）07:00–07:20」；不在同一天的两头都带日期 */
function rangeIn(startIso: string, endIso: string, zone: string, now: Date, copy: MaintenanceCopy): string {
  const [start, end] = [new Date(startIso), new Date(endIso)];
  const [a, b] = [zonedMoment(start, zone), zonedMoment(end, zone)];
  const from = dayText(start, zone, now, copy);
  if (a.year === b.year && a.date === b.date) return fill(copy.schedule.to, { from, to: b.time });
  return fill(copy.schedule.days, { from, to: dayText(end, zone, now, copy) });
}

/** 「每周一、三 07:00」 */
export function weeklyStartText(weekdays: number[], startTime: string, copy: MaintenanceCopy): string {
  if (weekdays.length === WEEK.length) return fill(copy.schedule.daily, { from: startTime });
  const days = WEEK.filter((d) => weekdays.includes(d)).map((d) => copy.weekday.every[d]).join(copy.weekday.join);
  return fill(copy.schedule.weekly, { days, from: startTime });
}

/** 什么时候：每周的写星期几、从几点到几点（时段的时区）；一次性的写哪天几点（看的人的时区） */
export function scheduleText(w: MaintenanceWindow, copy: MaintenanceCopy, { viewer, now }: Viewer): string {
  if (w.kind === "once") return rangeIn(w.startsAt ?? "", w.endsAt ?? "", viewer, now, copy);
  const startTime = w.startTime ?? "";
  const [hour, minute] = startTime.split(":").map(Number);
  const end = hour * 60 + minute + (w.durationMinutes ?? 0);
  const clock = `${String(Math.floor((end % DAY_MINUTES) / 60)).padStart(2, "0")}:${String(end % 60).padStart(2, "0")}`;
  return fill(end >= DAY_MINUTES ? copy.schedule.toNextDay : copy.schedule.to, { from: weeklyStartText(w.weekdays, startTime, copy), to: clock });
}

/** 正在进行的那一次或下一次；看的人那边的钟面不一样时 yours 另写一遍。已结束、停用的没有 */
export function occurrenceText(w: MaintenanceWindow, copy: MaintenanceCopy, { viewer, now }: Viewer): { when: string; yours: string | null } | null {
  if (!w.occurrence) return null;
  const { startsAt, endsAt } = w.occurrence;
  const zone = w.timeZone && knowsTimeZone(w.timeZone) ? w.timeZone : viewer;
  const [when, mine] = [rangeIn(startsAt, endsAt, zone, now, copy), rangeIn(startsAt, endsAt, viewer, now, copy)];
  return { when, yours: when === mine ? null : fill(copy.yours, { when: mine }) };
}

/** 盖住哪些对象；命名空间与对象都填了的，两样都要对得上 */
export function scopeText(s: { clusterId: string; namespace: string; subject: string }, copy: MaintenanceCopy): string {
  const { clusterId: cluster, namespace, subject } = s;
  if (subject) {
    const scope = fill(cluster ? copy.scope.clusterSubject : copy.scope.subject, { cluster, subject });
    return namespace ? fill(copy.scope.alsoNamespace, { scope, namespace }) : scope;
  }
  if (namespace) return fill(cluster ? copy.scope.clusterNamespace : copy.scope.namespace, { cluster, namespace });
  return cluster ? fill(copy.scope.cluster, { cluster }) : copy.scope.all;
}

export interface NowText {
  active: boolean;
  title: string;
  lines: string[];
}

/** 最上面那条：在时段里的写哪几条、几点结束；不在的写下一次。列表的先后是后端排好的（还没到的按下一次近的在前） */
export function nowText(windows: MaintenanceWindow[], copy: MaintenanceCopy, units: DurationUnits, at: Viewer): NowText {
  const active = windows.filter((w) => w.state === "active" && w.occurrence);
  if (active.length > 0) return { active: true, title: copy.now.active, lines: active.map((w) => endsText(w, copy, units, at)) };
  const next = windows.find((w) => w.state === "upcoming" && w.occurrence);
  const when = next && occurrenceText(next, copy, at);
  if (!next?.occurrence || !when) return { active: false, title: copy.now.idle, lines: [copy.now.noNext] };
  const ahead = spanText((new Date(next.occurrence.startsAt).getTime() - at.now.getTime()) / 1000, copy.ahead);
  const both = when.yours ? fill(copy.both, { when: when.when, yours: when.yours }) : when.when;
  return { active: false, title: copy.now.idle, lines: [fill(copy.now.next, { name: next.name, when: both, ahead })] };
}

function endsText(w: MaintenanceWindow, copy: MaintenanceCopy, units: DurationUnits, { viewer, now }: Viewer): string {
  const endsAt = new Date(w.occurrence?.endsAt ?? "");
  const [end, today] = [zonedMoment(endsAt, viewer), zonedMoment(now, viewer)];
  const minutes = Math.max(1, Math.ceil((endsAt.getTime() - now.getTime()) / 60_000));
  return fill(copy.now.activeOne, {
    name: w.name,
    end: end.year === today.year && end.date === today.date ? end.time : dayText(endsAt, viewer, now, copy),
    left: durationLabel(minutes * 60, units),
  });
}
