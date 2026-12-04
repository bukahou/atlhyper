/**
 * 时间的展示：多久以前、本地日期时间。只换算显示，时区用设备的（存与传都是 UTC）。
 */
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
  if (s < 60) return text.seconds.replace("{n}", String(s));
  if (s < 3600) return text.minutes.replace("{n}", String(Math.floor(s / 60)));
  if (s < 86400) return text.hours.replace("{n}", String(Math.floor(s / 3600)));
  return text.days.replace("{n}", String(Math.floor(s / 86400)));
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

/** 一段时长（秒）写成「3 分钟 / 5 小时 / 12 天」，取最大的整单位 */
export function spanText(seconds: number, text: { minutes: string; hours: string; days: string }): string {
  const s = Math.max(0, Math.floor(seconds));
  if (s >= 86400) return text.days.replace("{n}", String(Math.floor(s / 86400)));
  if (s >= 3600) return text.hours.replace("{n}", String(Math.floor(s / 3600)));
  return text.minutes.replace("{n}", String(Math.max(1, Math.floor(s / 60))));
}

/** 一段时间窗的长度写成「15 分钟 / 1 小时 / 24 小时 / 7 天」：能整除的取最大单位（整天从 2 天起，24 小时仍写小时），否则按分钟 */
export function windowText(seconds: number, text: { minutes: string; hours: string; days: string }): string {
  const m = Math.max(1, Math.round(seconds / 60));
  if (m >= 2 * 1440 && m % 1440 === 0) return text.days.replace("{n}", String(m / 1440));
  if (m % 60 === 0) return text.hours.replace("{n}", String(m / 60));
  return text.minutes.replace("{n}", String(m));
}
