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
