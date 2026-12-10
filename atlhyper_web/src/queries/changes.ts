/**
 * 变更时间线（资源抽屉、服务详情「最近的变更」）。直接调 api/ 并解包。
 */
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { getChanges, type ChangeListParams } from "@/api/changes";
import { changeKeys } from "./keys";
import { REFRESH } from "./refresh";

export function changesQuery(clusterId: string, params: ChangeListParams = {}) {
  return queryOptions({
    queryKey: changeKeys.list(clusterId, params),
    queryFn: async ({ signal }) => (await getChanges(clusterId, params, signal)).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 全集群的变更页：时间窗固定（调用方给 from / to），按后端给的 nextOffset 往前翻 */
export function changesPagesQuery(clusterId: string, params: Omit<ChangeListParams, "offset">) {
  return infiniteQueryOptions({
    queryKey: changeKeys.pages(clusterId, params),
    queryFn: async ({ signal, pageParam }) => (await getChanges(clusterId, { ...params, offset: pageParam }, signal)).data,
    initialPageParam: 0,
    getNextPageParam: (last) => last.nextOffset ?? undefined,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}
