/**
 * 容量页的取数、「重算」一项与「生成方案」。结果几小时才算一次，页面慢档刷新；有从这里生成的方案在执行或观察时快档刷新。
 * 要 metrics.read —— 有没有由调用方传进来；没有时页面用演示数据（不经过这里）。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getCapacityForecast, getCapacityRightsizing, listCapacityForecasts, proposeCapacityPlan, refreshCapacityForecast, type CapacityRightsizing, type CapacityWorkload } from "@/api/capacity";
import { capacityKeys, planKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

const RUNNING = new Set(["executing", "watching", "rolling_back"]);

export function capacityForecastsQuery(clusterId: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.forecasts(clusterId),
    queryFn: async ({ signal }) => withFields(await listCapacityForecasts(clusterId, signal), "summary", "items", "params", "nearLimit"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: canRead && clusterId !== "",
  });
}

export function capacityForecastQuery(clusterId: string, key: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.forecast(clusterId, key),
    queryFn: async ({ signal }) => withFields(await getCapacityForecast(clusterId, key, signal), "history", "projection"),
    staleTime: REFRESH.minute,
    enabled: canRead && clusterId !== "" && key !== "",
  });
}

export function capacityRightsizingQuery(clusterId: string, canRead: boolean) {
  return queryOptions({
    queryKey: capacityKeys.rightsizing(clusterId),
    queryFn: async ({ signal }) => withFields(await getCapacityRightsizing(clusterId, signal), "items", "plans"),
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
    // 被拒（建议已过时、对象已变）时重取一次表：建议与「暂不可用」的说明跟着后端走
    onError: async (_err, _w, _r, context) => {
      await context.client.invalidateQueries({ queryKey: capacityKeys.all });
    },
  });
}

/** 手动重算一项预测；成功后重取容量（列表与这一项的详情） */
export function refreshCapacityForecastMutation(clusterId: string) {
  return mutationOptions({
    mutationFn: (key: string) => refreshCapacityForecast(clusterId, key),
    onSuccess: async (_detail, _key, _r, context) => {
      await context.client.invalidateQueries({ queryKey: capacityKeys.all });
    },
  });
}
