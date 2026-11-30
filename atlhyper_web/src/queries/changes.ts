/**
 * 变更时间线（资源抽屉、服务详情「最近的变更」）。直接调 api/ 并解包。
 */
import { queryOptions } from "@tanstack/react-query";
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
