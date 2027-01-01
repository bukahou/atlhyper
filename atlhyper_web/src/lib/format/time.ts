/**
 * 时间的展示：多久以前、本地日期时间。只换算显示，时区用设备的（存与传都是 UTC）。
 */
import { fillCount } from "./template";

export interface AgoText {
  justNow: string;
  seconds: string; // {n}
  minutes: string;
  hours: string;
  days: string;
}

export function ago(iso: string | null | undefined, now: Date, text: AgoText): string {
  if (!iso) return "";
  const at = new Date(iso).getTime();
  if (Number.isNaN(at)) return "";
  const s = Math.max(0, Math.round((now.getTime() - at) / 1000));
  if (s < 5) return text.justNow;
  if (s < 60) return fillCount(text.seconds, s);
  if (s < 3600) return fillCount(text.minutes, Math.floor(s / 60));
  if (s < 86400) return fillCount(text.hours, Math.floor(s / 3600));
  return fillCount(text.days, Math.floor(s / 86400));
}

const pad = (n: number) => String(n).padStart(2, "0");

/** 「11-30 14:20」：同一年不写年份 */
export function shortDateTime(iso: string | null | undefined, now: Date): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`;
}

/** 「11-30」：同一年不写年份 */
export function shortDate(iso: string | null | undefined, now: Date): string {
  return shortDateTime(iso, now).split(" ")[0];
}

/** 一段时长（秒）写成「3 分钟 / 5 小时 / 12 天」，取最大的整单位 */
export function spanText(seconds: number, text: { minutes: string; hours: string; days: string }): string {
  const s = Math.max(0, Math.floor(seconds));
  if (s >= 86400) return fillCount(text.days, Math.floor(s / 86400));
  if (s >= 3600) return fillCount(text.hours, Math.floor(s / 3600));
  return fillCount(text.minutes, Math.max(1, Math.floor(s / 60)));
}

/** 一段时间窗的长度写成「15 分钟 / 1 小时 / 24 小时 / 7 天」：能整除的取最大单位（整天从 2 天起，24 小时仍写小时），否则按分钟 */
export function windowText(seconds: number, text: { minutes: string; hours: string; days: string }): string {
  const m = Math.max(1, Math.round(seconds / 60));
  if (m >= 2 * 1440 && m % 1440 === 0) return fillCount(text.days, m / 1440);
  if (m % 60 === 0) return fillCount(text.hours, m / 60);
  return fillCount(text.minutes, m);
}

/** 人自己按秒填的一段时长，照填的写：「330 秒 / 90 分钟 / 36 小时 / 2 天」，取能整除的最大单位，不四舍五入 */
export function enteredSecondsText(seconds: number, text: { seconds: string; minutes: string; hours: string; days: string }): string {
  if (seconds >= 86400 && seconds % 86400 === 0) return fillCount(text.days, seconds / 86400);
  if (seconds >= 3600 && seconds % 3600 === 0) return fillCount(text.hours, seconds / 3600);
  if (seconds >= 60 && seconds % 60 === 0) return fillCount(text.minutes, seconds / 60);
  return fillCount(text.seconds, seconds);
}

/** 两个时刻是不是落在不同的本地日期：跨天的时间轴与时间都要带日期，否则同一个「13:45」分不清是哪天 */
export function crossesDays(fromMs: number, toMs: number): boolean {
  const a = new Date(fromMs);
  const b = new Date(toMs);
  return a.getFullYear() !== b.getFullYear() || a.getMonth() !== b.getMonth() || a.getDate() !== b.getDate();
}

/** 时间轴刻度与悬停提示里的时刻：跨天时写「12-03 13:45」，否则「13:45」 */
export function clockText(t: number, withDate: boolean): string {
  const d = new Date(t);
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return withDate ? `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}` : hm;
}

/** 一段时间写成「12-04 03:00–09:00」：同一天日期只写一次，跨天时两头都带日期；写错的为空串 */
export function rangeText(fromIso: string, toIso: string): string {
  const a = Date.parse(fromIso);
  const b = Date.parse(toIso);
  if (Number.isNaN(a) || Number.isNaN(b)) return "";
  return crossesDays(a, b) ? `${clockText(a, true)} – ${clockText(b, true)}` : `${clockText(a, true)}–${clockText(b, false)}`;
}

/** 一串时刻（毫秒）的首尾跨不跨天；空数组为 false */
export function seriesCrossesDays(times: number[]): boolean {
  const ok = times.filter((t) => !Number.isNaN(t));
  return ok.length > 1 && crossesDays(Math.min(...ok), Math.max(...ok));
}

/** 一行的时刻（日志、链路列表）：withDate 时前面带「月-日」，精确到秒（ms 时到毫秒） */
export function rowTime(iso: string, withDate: boolean, ms = false): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const hms = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}${ms ? `.${String(d.getMilliseconds()).padStart(3, "0")}` : ""}`;
  return withDate ? `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hms}` : hms;
}

/** 看的人的设备时区（IANA 名；读不到时 UTC）：只交给后端按看的人的日历切天，存与传仍是 UTC */
export function deviceTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}
