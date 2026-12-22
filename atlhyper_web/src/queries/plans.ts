/**
 * 方案的查询与四个写操作。有方案在执行、观察或改回去时 10 秒一刷，否则慢档。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { approvePlan, keepPlan, listPlans, listUnverifiedPlans, verifyPlan, withdrawPlan, type ActionPlan, type PlanVerification } from "@/api/plans";
import { aiopsKeys, capacityKeys, planKeys } from "./keys";
import { REFRESH } from "./refresh";

const RUNNING = new Set(["executing", "watching", "rolling_back"]);
const CAPACITY_SOURCE = "capacity";

export function plansQuery(clusterId: string, incidentId: string) {
  return queryOptions({
    queryKey: planKeys.incident(clusterId, incidentId),
    queryFn: ({ signal }) => listPlans(clusterId, incidentId, signal),
    refetchInterval: (q) => (q.state.data?.plans.some((p) => RUNNING.has(p.status)) ? REFRESH.fast : REFRESH.slow),
    staleTime: REFRESH.fast,
    enabled: clusterId !== "" && incidentId !== "",
  });
}

/** 待核实的方案（总览与事件列表上方那一块）；没有读方案的权限时不取 */
export function unverifiedPlansQuery(clusterId: string, canRead: boolean) {
  return queryOptions({
    queryKey: planKeys.unverified(clusterId),
    queryFn: ({ signal }) => listUnverifiedPlans(clusterId, signal),
    refetchInterval: REFRESH.slow,
    enabled: clusterId !== "" && canRead,
  });
}

/**
 * 批准 / 只要方案之后重取方案；从容量页生成的另重取容量（那一页的建议与方案列表是同一次取回来的）。
 * 被拒时方案可能已经作废或被取代，不知道是哪个来源的：两样都重取
 */
async function refreshAfterAction(client: QueryClient, plan: ActionPlan | undefined) {
  const jobs = [client.invalidateQueries({ queryKey: planKeys.all })];
  if (!plan || plan.source === CAPACITY_SOURCE) jobs.push(client.invalidateQueries({ queryKey: capacityKeys.all }));
  await Promise.all(jobs);
}

/** 批准并执行；之后状态在后台变成观察中或失败 */
export function approvePlanMutation() {
  return mutationOptions({
    mutationFn: (id: string) => approvePlan(id),
    onSettled: (plan, _err, _id, _r, context) => refreshAfterAction(context.client, plan),
  });
}

/** 撤回：指令还没被 Agent 取走时才撤得掉；被拒（已取走）时也重取，页面跟着变成执行中的样子 */
export function withdrawPlanMutation() {
  return mutationOptions({
    mutationFn: (id: string) => withdrawPlan(id),
    onSettled: (plan, _err, _id, _r, context) => refreshAfterAction(context.client, plan),
  });
}

/** 只要方案，不执行 */
export function keepPlanMutation() {
  return mutationOptions({
    mutationFn: (id: string) => keepPlan(id),
    onSettled: (plan, _err, _id, _r, context) => refreshAfterAction(context.client, plan),
  });
}

/** 核实：待核实的那几处（方案、事件列表上的标记）都跟着重取；刚被别人核实过而被拒时也重取 */
export function verifyPlanMutation() {
  return mutationOptions({
    mutationFn: ({ id, body }: { id: string; body: PlanVerification }) => verifyPlan(id, body),
    onSettled: async (plan, _err, _vars, _r, context) => {
      await Promise.all([refreshAfterAction(context.client, plan), context.client.invalidateQueries({ queryKey: aiopsKeys.all })]);
    },
  });
}
