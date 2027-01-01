/**
 * 维护时段的表单（纯函数）：草稿 ⇄ 请求体、哪一项填得不对、表单下面实时那一句。
 * 上限（最长几分钟、名字几个字）由后端随列表给，这里不写死；最终以后端的校验为准。
 */
import type { MaintenanceLimits, MaintenanceWindow, MaintenanceWindowRequest } from "@/api/maintenance";
import { parseLocalInputValue, toLocalInputValue } from "@/lib/notify-silence-input";
import { fill } from "@/lib/format/template";
import { deviceTimeZone } from "@/lib/format/time";
import { durationLabel, type DurationUnits } from "@/ui/incidents/format";
import { dayText, scopeText, weeklyStartText, type MaintenanceCopy } from "./window-text";
import { allTimeZones } from "./zoned-time";

export interface MaintenanceDraft {
  kind: "weekly" | "once";
  name: string;
  clusterId: string;
  namespace: string;
  subject: string;
  weekdays: number[];
  /** HH:MM，按 timeZone */
  startTime: string;
  timeZone: string;
  /** 一次性的开始：datetime-local 输入框的值（看的人的时间） */
  startsAtLocal: string;
  /** 两种共用：输入框里的字 */
  durationMinutes: string;
  enabled: boolean;
  /** 改一条一次性的时：原来的起止与它们在输入框里的样子。没动过时间就原样存回去，不丢掉秒 */
  saved?: { startsAt: string; endsAt: string; startsAtLocal: string; durationMinutes: string };
}

export type MaintenanceProblem = "nameRequired" | "nameTooLong" | "weekdaysRequired" | "startTimeRequired" | "startsAtRequired" | "durationInvalid" | "alreadyOver";
export type MaintenanceField = "name" | "weekdays" | "startTime" | "startsAt" | "duration";

const DEFAULT_MINUTES = "30";
const COMMON_MINUTES = [10, 20, 30, 60, 120, 240];

export function newWindowDraft(zone: string): MaintenanceDraft {
  return { kind: "weekly", name: "", clusterId: "", namespace: "", subject: "", weekdays: [], startTime: "", timeZone: zone, startsAtLocal: "", durationMinutes: DEFAULT_MINUTES, enabled: true };
}

/** 空状态里举的那个例子：每周一 07:00、20 分钟 */
export function exampleDraft(zone: string, name: string): MaintenanceDraft {
  return { ...newWindowDraft(zone), name, weekdays: [1], startTime: "07:00", durationMinutes: "20" };
}

export function draftFromWindow(w: MaintenanceWindow, zone: string): MaintenanceDraft {
  const base = { ...newWindowDraft(w.timeZone ?? zone), kind: w.kind, name: w.name, clusterId: w.clusterId, namespace: w.namespace, subject: w.subject, enabled: w.enabled };
  if (w.kind === "weekly") return { ...base, weekdays: w.weekdays, startTime: w.startTime ?? "", durationMinutes: String(w.durationMinutes ?? "") };
  const [startsAt, endsAt] = [w.startsAt ?? "", w.endsAt ?? ""];
  const startsAtLocal = toLocalInputValue(new Date(startsAt));
  const durationMinutes = String(Math.max(1, Math.round((Date.parse(endsAt) - Date.parse(startsAt)) / 60_000)));
  return { ...base, startsAtLocal, durationMinutes, saved: { startsAt, endsAt, startsAtLocal, durationMinutes } };
}

/** 填的是正整数才有值 */
function minutesOf(d: MaintenanceDraft): number | null {
  const text = d.durationMinutes.trim();
  return /^\d+$/.test(text) && Number(text) > 0 ? Number(text) : null;
}

/** 请求体；时间没填完整的为 null（别的项由 draftProblems 说） */
export function requestFromDraft(d: MaintenanceDraft): MaintenanceWindowRequest | null {
  const minutes = minutesOf(d);
  const common = { name: d.name.trim(), clusterId: d.clusterId, namespace: d.namespace.trim(), subject: d.subject.trim(), enabled: d.enabled };
  if (d.kind === "weekly") {
    if (minutes === null || d.startTime === "") return null;
    return { ...common, kind: "weekly", weekdays: d.weekdays, startTime: d.startTime, durationMinutes: minutes, timeZone: d.timeZone };
  }
  if (d.saved && d.saved.startsAtLocal === d.startsAtLocal && d.saved.durationMinutes === d.durationMinutes) {
    return { ...common, kind: "once", startsAt: d.saved.startsAt, endsAt: d.saved.endsAt };
  }
  const start = parseLocalInputValue(d.startsAtLocal);
  if (minutes === null || !start) return null;
  return { ...common, kind: "once", startsAt: start.toISOString(), endsAt: new Date(start.getTime() + minutes * 60_000).toISOString() };
}

/** 已有的一条照搬成请求体（只带这一种用的字段）：停用 / 启用时只换开关 */
export function requestFromWindow(w: MaintenanceWindow, enabled = w.enabled): MaintenanceWindowRequest {
  const common = { name: w.name, clusterId: w.clusterId, namespace: w.namespace, subject: w.subject, enabled };
  if (w.kind === "once") return { ...common, kind: "once", startsAt: w.startsAt, endsAt: w.endsAt };
  return { ...common, kind: "weekly", weekdays: w.weekdays, startTime: w.startTime, durationMinutes: w.durationMinutes, timeZone: w.timeZone };
}

/** 哪一项填得不对，写在那一项下面；都对时为空对象。已经过去的一次性时段只在新建时拦：已结束的还要能改名 */
export function draftProblems(d: MaintenanceDraft, limits: MaintenanceLimits, now: Date, editing: boolean): Partial<Record<MaintenanceField, MaintenanceProblem>> {
  const problems: Partial<Record<MaintenanceField, MaintenanceProblem>> = {};
  const name = d.name.trim();
  if (name === "") problems.name = "nameRequired";
  else if (Array.from(name).length > limits.maxNameLength) problems.name = "nameTooLong";
  const minutes = minutesOf(d);
  if (minutes === null || minutes > limits.maxDurationMinutes) problems.duration = "durationInvalid";
  if (d.kind === "weekly") {
    if (d.weekdays.length === 0) problems.weekdays = "weekdaysRequired";
    if (d.startTime === "") problems.startTime = "startTimeRequired";
    return problems;
  }
  const start = parseLocalInputValue(d.startsAtLocal);
  if (!start) problems.startsAt = "startsAtRequired";
  else if (!editing && minutes !== null && start.getTime() + minutes * 60_000 <= now.getTime()) problems.startsAt = "alreadyOver";
  return problems;
}

/** 在「还差」里的先后：与表单从上到下一致 */
const FIELD_ORDER: MaintenanceField[] = ["name", "weekdays", "startTime", "startsAt", "duration"];

/** 表单下面实时那一句：这样设之后是什么；没填完时写还差哪几项 */
export function previewText(d: MaintenanceDraft, limits: MaintenanceLimits, copy: MaintenanceCopy, units: DurationUnits, now: Date, editing: boolean): { ok: boolean; text: string } {
  const problems = draftProblems(d, limits, now, editing);
  const missing = FIELD_ORDER.flatMap((f) => problems[f] ?? []).map((p) => copy.missing[p]);
  if (missing.length > 0) return { ok: false, text: fill(copy.form.previewMissing, { missing: missing.join(copy.listJoin) }) };
  const start = parseLocalInputValue(d.startsAtLocal);
  const when = d.kind === "weekly" || !start ? weeklyStartText(d.weekdays, d.startTime, copy) : dayText(start, deviceTimeZone(), now, copy);
  const scope = scopeText({ clusterId: d.clusterId, namespace: d.namespace.trim(), subject: d.subject.trim() }, copy);
  return { ok: true, text: fill(copy.form.preview, { when, d: durationLabel((minutesOf(d) ?? 0) * 60, units), scope }) };
}

export function toggleWeekday(weekdays: number[], day: number): number[] {
  return (weekdays.includes(day) ? weekdays.filter((d) => d !== day) : [...weekdays, day]).sort((a, b) => a - b);
}

/** 点一下就填上的几个常用时长（分钟），不超过后端给的上限 */
export function durationChoices(limits: MaintenanceLimits): number[] {
  return COMMON_MINUTES.filter((m) => m <= limits.maxDurationMinutes);
}

/** 时区的选项：看的人的在最前，已经存下的那个一定在里面 */
export const timeZoneChoices = (device: string, saved: string): string[] => allTimeZones([device, saved]);
