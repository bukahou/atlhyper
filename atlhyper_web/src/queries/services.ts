/**
 * 服务列表 / 详情 / 依赖图（新界面）。直接调 api/ 并解包；按默认档轮询，没有集群时不启用。
 * 数按顶栏的时间窗（后端按窗口现查；最近 15 分钟用快照），时间窗进键。
 */
import { queryOptions } from "@tanstack/react-query";
import { getServiceDetail, getServiceMap, getServiceReleases, getServiceRows, type ServiceWindowParams } from "@/api/observe-services";
import type { HistorySpan } from "@/api/node-metrics";
import { getServiceHistory, type ServiceSeriesScope } from "@/api/observe-apm";
import type { TimeRangeParams } from "@/lib/time-range";
import { serviceKeys } from "./keys-ui";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

function toWindow(range: TimeRangeParams): ServiceWindowParams {
  return {
    ...(range.since ? { time_range: range.since } : {}),
    ...(range.startTime ? { start_time: range.startTime } : {}),
    ...(range.endTime ? { end_time: range.endTime } : {}),
  };
}

/** envGroup：看哪一组环境（空串 = 全部；null = 还不知道，先不取） */
export function serviceRowsQuery(clusterId: string, range: TimeRangeParams, envGroup: string | null = "") {
  const window = toWindow(range);
  return queryOptions({
    queryKey: [...serviceKeys.list(clusterId), window, { envGroup }] as const,
    queryFn: async ({ signal }) => withFields((await getServiceRows(clusterId, window, envGroup ?? "", signal)).data, "apps", "untraced", "facets"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "" && envGroup !== null,
  });
}

export function serviceDetailQuery(clusterId: string, namespace: string, name: string, range: TimeRangeParams, env?: string) {
  const window = toWindow(range);
  return queryOptions({
    queryKey: [...serviceKeys.detail(clusterId, namespace, name), window, { env: env ?? null }] as const,
    queryFn: async ({ signal }) => withFields((await getServiceDetail(clusterId, namespace, name, window, env, signal)).data, "service"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}

/** 服务详情图上的发布与前后对比（与详情同一个时间窗） */
export function serviceReleasesQuery(clusterId: string, namespace: string, name: string, range: TimeRangeParams) {
  const window = toWindow(range);
  return queryOptions({
    queryKey: [...serviceKeys.releases(clusterId, namespace, name), window] as const,
    queryFn: async ({ signal }) => withFields((await getServiceReleases(clusterId, namespace, name, window, signal)).data, "releases"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}

export function serviceMapQuery(clusterId: string, range: TimeRangeParams) {
  const window = toWindow(range);
  return queryOptions({
    queryKey: [...serviceKeys.map(clusterId), window] as const,
    queryFn: async ({ signal }) => withFields((await getServiceMap(clusterId, window, signal)).data, "nodes", "boxes"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** 一个服务的历史（起点早于 8 天的由主控存着的给，最长 1 年；一小时才多一格，按分钟刷新） */
export function serviceHistoryQuery(clusterId: string, name: string, span: HistorySpan, scope: ServiceSeriesScope) {
  return queryOptions({
    queryKey: serviceKeys.history(clusterId, name, span, scope),
    queryFn: async ({ signal }) => withFields((await getServiceHistory(clusterId, name, span, scope, signal)).data.data, "points"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && name !== "",
  });
}
