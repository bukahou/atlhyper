/**
 * 在等人的方案怎么说（纯函数，只做展示映射）：等批准，还是批准了也不会执行、要去 git 或 HPA 里改（后端给 manualEdit）。
 */
import type { ActionPlan } from "@/api/plans";
import { fill } from "@/lib/format/template";

type ManualEdit = ActionPlan["manualEdit"];

export interface PlanWaitingCopy {
  planWaiting: Record<ManualEdit, string>;
  /** {n} */
  plansWaiting: Record<ManualEdit | "mixed", string>;
}

/** 「有一个方案等你批准」「有 2 个方案要你去 git 里改」；要做的不一样时说「等你处理」；一份都没有时为空串 */
export function plansWaitingText(waiting: Pick<ActionPlan, "manualEdit">[], c: PlanWaitingCopy): string {
  if (waiting.length === 0) return "";
  const todo = waiting[0].manualEdit;
  if (waiting.length === 1) return c.planWaiting[todo];
  return fill(c.plansWaiting[waiting.every((p) => p.manualEdit === todo) ? todo : "mixed"], { n: waiting.length });
}
