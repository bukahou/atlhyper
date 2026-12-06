import { fill } from "@/ui/format/template";

/**
 * 错误预算还剩多少的写法（只做显示）：用完了（≤ 0；超支时后端给负数，下限 -100）写「已用完」、不带单位，不写负数；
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

/** 目标窗口的写法（表头、页头用）：各入口一样时「7 天」，不一样时（后端给 0）写 mixed 那句 */
export function targetSpanText(windowDays: number, t: { days: string; mixed: string }): string {
  return windowDays > 0 ? fill(t.days, { n: windowDays }) : t.mixed;
}

/**
 * SLO 页选中哪个入口：地址里点名的优先；否则选后端给的预算最紧的（summary.tightestBudget，只在有数据的入口里挑）；
 * 都没有数据时退回第一个
 */
export function selectedDomain<T extends { domain: string }>(domains: T[], host: string, tightest: string | undefined): T | undefined {
  return domains.find((d) => d.domain === host) ?? domains.find((d) => d.domain === tightest) ?? domains[0];
}
