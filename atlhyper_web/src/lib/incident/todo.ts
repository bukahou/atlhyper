/**
 * 「怎么办」要列哪几样（纯函数）：在等人的方案、调查给的建议（已经建成方案的不再列一遍）、改代码的建议、能不能认作新的平时。
 * 一样都没有时这一块不出现
 */
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import type { ActionPlan } from "@/api/plans";

/** 要人批准、要人去别处改的方案 */
export const waitingPlans = (plans: ActionPlan[]): ActionPlan[] => plans.filter((p) => p.status === "proposed");

export interface Todo {
  proposals: IncidentInvestigation["proposals"];
  fix: NonNullable<IncidentInvestigation["findings"]["codeFixes"]>[number] | undefined;
  newUsual: boolean;
  empty: boolean;
}

export function todoOf(x: Pick<IncidentDetail, "newUsual">, investigation: IncidentInvestigation | undefined, plans: ActionPlan[]): Todo {
  const waiting = waitingPlans(plans);
  const proposals = (investigation?.proposals ?? []).filter((p) => !waiting.some((w) => w.title === p.title));
  const fix = investigation?.findings.codeFixes?.[0];
  const newUsual = !!x.newUsual;
  return { proposals, fix, newUsual, empty: proposals.length === 0 && !fix && !newUsual };
}
