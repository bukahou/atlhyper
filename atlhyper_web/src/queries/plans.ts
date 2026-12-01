/**
 * 方案的查询与两个写操作。有方案在执行、观察或改回去时 10 秒一刷，否则慢档。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { approvePlan, keepPlan, listPlans, type ActionPlan } from "@/api/plans";
import { planKeys } from "./keys";
import { REFRESH } from "./refresh";

const RUNNING = new Set(["executing", "watching", "rolling_back"]);

export function plansQuery(clusterId: string, incidentId: string) {
  return queryOptions({
    queryKey: planKeys.incident(clusterId, incidentId),
    queryFn: ({ signal }) => listPlans(clusterId, incidentId, signal),
    refetchInterval: (q) => ((q.state.data ?? []).some((p: ActionPlan) => RUNNING.has(p.status)) ? REFRESH.fast : REFRESH.slow),
    staleTime: REFRESH.fast,
    enabled: clusterId !== "" && incidentId !== "",
  });
}

/** 批准并执行；成功后重取方案（状态随后在后台变成观察中或失败） */
export function approvePlanMutation() {
  return mutationOptions({
    mutationFn: (id: string) => approvePlan(id),
    onSuccess: (_plan, _id, _r, context) => context.client.invalidateQueries({ queryKey: planKeys.all }),
  });
}

/** 只要方案，不执行 */
export function keepPlanMutation() {
  return mutationOptions({
    mutationFn: (id: string) => keepPlan(id),
    onSuccess: (_plan, _id, _r, context) => context.client.invalidateQueries({ queryKey: planKeys.all }),
  });
}
