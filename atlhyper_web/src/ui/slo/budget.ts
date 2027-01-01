import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

/**
 * 还能错的剩多少的写法（只做显示）：用完了（≤ 0；超支时后端给负数，下限 -100）写「已用完」、不带单位，不写负数；
 * 有但不到 0.5% 写「<1」（不写成 0，免得看成用完了），其余取整，单位 %。
 */
export function budgetLeft(pct: number, exhausted: string): { value: string; unit: string } {
  if (pct <= 0) return { value: exhausted, unit: "" };
  return { value: pct < 0.5 ? "<1" : String(Math.round(pct)), unit: "%" };
}

/** budgetLeft 连成一段文字（表格、图上悬停的读数） */
export function budgetLeftText(pct: number, exhausted: string): string {
  const b = budgetLeft(pct, exhausted);
  return b.value + b.unit;
}

/** 目标窗口的写法：各网址一样时「7 天」，不一样时（后端给 0）写 mixed 那句 */
export function targetSpanText(windowDays: number, t: { days: string; mixed: string }): string {
  return windowDays > 0 ? fill(t.days, { n: windowDays }) : t.mixed;
}

/** 成功率最多两位小数，往下舍：四舍五入会把 99.895 写成 99.9，看着和目标一样却没达标 */
export function availabilityText(pct: number): string {
  return `${Math.floor(pct * 100 + 1e-6) / 100}%`;
}

/** 「现在 / 目标」两个耗时：单位一样时只在后面写一次（211 / 300 毫秒） */
export function msPair(nowMs: number, targetMs: number, units: { ms: string; s: string }): { now: string; target: string } {
  const target = msText(targetMs, units);
  const [value, unit] = msText(nowMs, units).split(" ");
  return { now: unit && target.endsWith(` ${unit}`) ? value : msText(nowMs, units), target };
}
