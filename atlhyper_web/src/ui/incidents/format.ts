/**
 * 事件的显示写法（纯函数）：持续多久、严重度与状态对应的颜色（只是颜色映射，等级由后端给）。
 */
import type { Tone } from "@/ui/primitives/basic";
import { fill } from "@/ui/format/template";

export function durationLabel(seconds: number, u: { s: string; m: string; h: string; d: string }): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return fill(u.s, { n: s });
  if (s < 3600) return fill(u.m, { n: Math.round(s / 60) });
  if (s < 86400) return fill(u.h, { h: Math.floor(s / 3600), m: Math.floor((s % 3600) / 60) });
  return fill(u.d, { d: Math.floor(s / 86400), h: Math.floor((s % 86400) / 3600) });
}

export const SEVERITY_TONE: Record<string, Tone> = { critical: "crit", high: "crit", medium: "warn", low: "" };

/** 还在异常中（warning / incident）——与后端「进行中」同一口径 */
export const isActive = (state: string) => state === "warning" || state === "incident";

/** 链上的延迟要精确到秒（20 秒、1 分 30 秒），与「持续多久」的粗粒度写法分开 */
export function delayLabel(seconds: number, u: { s: string; ms: string; m: string; h: string }): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return fill(u.s, { n: s });
  if (s < 3600) return s % 60 ? fill(u.ms, { m: Math.floor(s / 60), s: s % 60 }) : fill(u.m, { m: s / 60 });
  return fill(u.h, { h: Math.floor(s / 3600), m: Math.floor((s % 3600) / 60) });
}
