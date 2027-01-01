/**
 * 自动调查在调用前因额度用完没有调用：哪个用途、每天 / 每月、哪一项、什么时候恢复（后端给结构化字段，这里只填模板）。
 * 时间线那一条与调查卡「还没查过」那里共用这一句
 */
import type { components } from "@/types/api.gen";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { fill } from "@/lib/format/template";

type Exhaustion = components["schemas"]["AIBudgetExhaustion"];

export function budgetSkipText(
  b: Exhaustion,
  t: Pick<IncidentDetailTranslations, "timelineInvestigationSkipped" | "budgetSkipPeriods" | "budgetSkipLimits">,
  roles: Record<string, string>,
  formatTime: (iso: string) => string,
): string {
  return fill(t.timelineInvestigationSkipped.budget, {
    role: roles[b.role] ?? b.role,
    period: t.budgetSkipPeriods[b.period] ?? b.period,
    limit: t.budgetSkipLimits[b.limit] ?? b.limit,
    time: formatTime(b.resetsAt),
  });
}
