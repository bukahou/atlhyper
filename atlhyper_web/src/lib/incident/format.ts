/**
 * 事件的显示写法（纯函数）：持续多久、严重度与状态对应的颜色（只是颜色映射，等级由后端给）。
 */
import type { Tone } from "@/types/tone";
import { fill } from "@/lib/format/template";

/** 持续多久的单位写法：整点、整天用 hOnly / dOnly（「1 小时」，不写「1 小时 0 分钟」） */
export type DurationUnits = { s: string; m: string; h: string; hOnly: string; d: string; dOnly: string };

export function durationLabel(seconds: number, u: DurationUnits): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return fill(u.s, { n: s });
  if (s < 3600) {
    const n = Math.round(s / 60);
    return n === 60 ? fill(u.hOnly, { h: 1 }) : fill(u.m, { n });
  }
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return m === 0 ? fill(u.hOnly, { h }) : fill(u.h, { h, m });
  }
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  return h === 0 ? fill(u.dOnly, { d }) : fill(u.d, { d, h });
}

/** 实际出问题的时长（后端给的各段相加）；复发过时写明是几段相加，不把中间恢复的时间算进去。
 * 失联关闭的（后端给 endUnknown）不知道何时结束：写 endUnknownText，不写数 */
export function activeDurationText(
  x: { activeSeconds: number; episodes: number; endUnknown?: boolean },
  u: DurationUnits,
  episodesSum: string,
  endUnknownText: string,
): string {
  if (x.endUnknown) return endUnknownText;
  const d = durationLabel(x.activeSeconds, u);
  return x.episodes > 1 ? d + fill(episodesSum, { n: x.episodes }) : d;
}

export const SEVERITY_TONE: Record<string, Tone> = { critical: "crit", high: "crit", medium: "warn", low: "" };

/** 严重度徽标用实心的档（与「高」同色系，一眼分得开）：只有严重 */
export const severityStrong = (severity: string) => severity === "critical";

/** 还在异常中（warning / incident）——与后端「进行中」同一口径 */
export const isActive = (state: string) => state === "warning" || state === "incident";

/** 现在按计划内的中断算：后端给了 expected、还没转成正常故障（转的时刻 overdueAt 为空） */
export const isPlanned = (x: { expected: { overdueAt: string | null } | null }): boolean => !!x.expected && !x.expected.overdueAt;

/** 链上的延迟要精确到秒（20 秒、1 分 30 秒），与「持续多久」的粗粒度写法分开 */
export function delayLabel(seconds: number, u: { s: string; ms: string; m: string; h: string; hOnly: string }): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return fill(u.s, { n: s });
  if (s < 3600) return s % 60 ? fill(u.ms, { m: Math.floor(s / 60), s: s % 60 }) : fill(u.m, { m: s / 60 });
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  return m === 0 ? fill(u.hOnly, { h }) : fill(u.h, { h, m });
}

/** 事件「现在」那一格：因失联关闭的（后端给的关闭原因 stale）写失联关闭，人认作新的平时的写当作新的平时，都不写已恢复；
 * 计划内的中断没有恢复观察期，确认恢复后等关闭的那一会儿就写已恢复；其余按状态 */
export function incidentStateText(
  x: { state: string; closeReason: string; expected: { overdueAt: string | null } | null },
  copy: { state: Record<string, string>; stateLost: string },
  newUsual: string,
): string {
  if (x.closeReason === "stale") return copy.stateLost;
  if (x.closeReason === "new_usual") return newUsual;
  if (x.state === "recovery" && isPlanned(x)) return copy.state.stable;
  return copy.state[x.state] ?? x.state;
}
