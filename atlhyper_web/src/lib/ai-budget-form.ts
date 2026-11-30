/**
 * AI 用途（角色）的预算表单：上限、自动触发、降级模型。新旧界面共用。
 * 上限以文本编辑，0 = 不限；只有后台分析与深度分析会被自动触发，触发方式与定时窗口只对深度分析有效。
 */
import type { BudgetUpdateRequest, RoleBudget } from "@/api/ai-provider";

export const AI_ROLES = ["chat", "analysis", "background"] as const;
export type AIRole = (typeof AI_ROLES)[number];

export const BUDGET_LIMIT_FIELDS = [
  "monthlyInputTokenLimit",
  "monthlyOutputTokenLimit",
  "monthlyCallLimit",
  "dailyInputTokenLimit",
  "dailyOutputTokenLimit",
  "dailyCallLimit",
] as const;
export type BudgetLimitField = (typeof BUDGET_LIMIT_FIELDS)[number];

export const AUTO_TRIGGER_SEVERITIES = ["critical", "high", "medium", "low", "off"] as const;
export type AutoTriggerSeverity = (typeof AUTO_TRIGGER_SEVERITIES)[number];
export const AUTO_TRIGGER_MODES = ["auto", "manual", "schedule"] as const;
export type AutoTriggerMode = (typeof AUTO_TRIGGER_MODES)[number];

/** 哪个用途会被自动触发（读的是后端各自用到的字段：后台分析看最低严重度；深度分析看触发方式、定时窗口与最低严重度） */
export function roleAutoTrigger(role: string): { severity: boolean; mode: boolean } {
  if (role === "analysis") return { severity: true, mode: true };
  if (role === "background") return { severity: true, mode: false };
  return { severity: false, mode: false };
}

export interface BudgetDraft {
  limits: Record<BudgetLimitField, string>;
  autoTriggerMinSeverity: AutoTriggerSeverity;
  autoTriggerMode: AutoTriggerMode;
  scheduleStartTime: string;
  scheduleEndTime: string;
  fallbackProviderId: number | null;
}

const asSeverity = (v: string): AutoTriggerSeverity => ((AUTO_TRIGGER_SEVERITIES as readonly string[]).includes(v) ? (v as AutoTriggerSeverity) : "critical");
const asMode = (v: string | undefined): AutoTriggerMode => ((AUTO_TRIGGER_MODES as readonly string[]).includes(v ?? "") ? (v as AutoTriggerMode) : "auto");

export function budgetDraftFrom(budget: RoleBudget): BudgetDraft {
  const limits = Object.fromEntries(BUDGET_LIMIT_FIELDS.map((f) => [f, String(budget[f] ?? 0)])) as Record<BudgetLimitField, string>;
  return {
    limits,
    autoTriggerMinSeverity: asSeverity(budget.autoTriggerMinSeverity),
    autoTriggerMode: asMode(budget.autoTriggerMode),
    scheduleStartTime: budget.scheduleStartTime ?? "",
    scheduleEndTime: budget.scheduleEndTime ?? "",
    fallbackProviderId: budget.fallbackProviderId,
  };
}

export type BudgetDraftProblem = BudgetLimitField | "scheduleIncomplete";

const isNonNegativeInteger = (text: string) => /^\d+$/.test(text.trim());
const isClock = (text: string) => /^([01]\d|2[0-3]):[0-5]\d$/.test(text);

export function budgetDraftProblems(draft: BudgetDraft, role: string): BudgetDraftProblem[] {
  const problems: BudgetDraftProblem[] = BUDGET_LIMIT_FIELDS.filter((f) => !isNonNegativeInteger(draft.limits[f]));
  if (roleAutoTrigger(role).mode && draft.autoTriggerMode === "schedule" && !(isClock(draft.scheduleStartTime) && isClock(draft.scheduleEndTime))) {
    problems.push("scheduleIncomplete");
  }
  return problems;
}

/** 请求体：上限全部显式传；只带这个用途用得到的触发字段；降级模型传 null = 不用 */
export function budgetChangesFromDraft(draft: BudgetDraft, role: string): BudgetUpdateRequest {
  const body: BudgetUpdateRequest = { fallbackProviderId: draft.fallbackProviderId };
  for (const f of BUDGET_LIMIT_FIELDS) body[f] = Number(draft.limits[f].trim());
  const trigger = roleAutoTrigger(role);
  if (trigger.severity) body.autoTriggerMinSeverity = draft.autoTriggerMinSeverity;
  if (trigger.mode) {
    body.autoTriggerMode = draft.autoTriggerMode;
    if (draft.autoTriggerMode === "schedule") {
      body.scheduleStartTime = draft.scheduleStartTime;
      body.scheduleEndTime = draft.scheduleEndTime;
    }
  }
  return body;
}
