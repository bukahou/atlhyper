/**
 * AI 额度用完时的一句话：哪个用途、哪个周期、什么时候恢复（后端在错误分段里给结构化字段，这里只填模板）。
 */
import type { ChatBudgetExhaustion } from "@/types/ai-chat";
import { fill } from "@/lib/format/template";

export interface BudgetExhaustedTexts {
  /** {role} {period} {time} */
  budgetExhausted: string;
  budgetPeriods: Record<string, string>;
}

export function budgetExhaustedText(
  b: ChatBudgetExhaustion,
  texts: BudgetExhaustedTexts,
  roles: Record<string, string>,
  formatTime: (iso: string) => string,
): string {
  return fill(texts.budgetExhausted, { role: roles[b.role] ?? b.role, period: texts.budgetPeriods[b.period] ?? b.period, time: formatTime(b.resetsAt) });
}
