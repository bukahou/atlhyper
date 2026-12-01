/**
 * 容量页的取数与「生成方案」。结果几小时才算一次，页面慢档刷新；有从这里生成的方案在执行或观察时快档刷新。
 * 要 metrics.read —— 有没有由调用方传进来；没有时页面用演示数据（不经过这里）。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getCapacityForecast, getCapacityRightsizing, listCapacityForecasts, proposeCapacityPlan, type CapacityRightsizing, type CapacityWorkload } from "@/api/capacity";
import { capacityKeys, planKeys } from "./keys";
import { REFRESH } from "./refresh";

const RUNNING = new Set(["executing", "watching", "rolling_back"]);

export function capacityForecastsQuery(clusterId: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.forecasts(clusterId),
    queryFn: ({ signal }) => listCapacityForecasts(clusterId, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: canRead && clusterId !== "",
  });
}

export function capacityForecastQuery(clusterId: string, key: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.forecast(clusterId, key),
    queryFn: ({ signal }) => getCapacityForecast(clusterId, key, signal),
    staleTime: REFRESH.minute,
    enabled: canRead && clusterId !== "" && key !== "",
  });
}

export function capacityRightsizingQuery(clusterId: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.rightsizing(clusterId),
    queryFn: ({ signal }) => getCapacityRightsizing(clusterId, signal),
    refetchInterval: (q) => ((q.state.data as CapacityRightsizing | undefined)?.plans.some((p) => RUNNING.has(p.status)) ? REFRESH.fast : REFRESH.minute),
    staleTime: REFRESH.fast,
    enabled: canRead && clusterId !== "",
  });
}

/** 生成方案；成功后重取容量（方案列表在其中）与全部方案 */
export function proposeCapacityPlanMutation(clusterId: string) {
  return mutationOptions({
    mutationFn: (w: CapacityWorkload) => proposeCapacityPlan(clusterId, w),
    onSuccess: async (_plan, _w, _r, context) => {
      await Promise.all([context.client.invalidateQueries({ queryKey: capacityKeys.all }), context.client.invalidateQueries({ queryKey: planKeys.all })]);
    },
  });
}
