/**
 * 变更时间线（资源抽屉、服务详情「最近的变更」）。直接调 api/ 并解包。
 */
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { getChanges, type ChangeDay, type ChangeListParams, type ChangeRowsResponse } from "@/api/changes";
import { UnreadableResponse, withFields } from "@/lib/unreadable";
import { changeKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 变更记录保留多久，也是一次最长看多久 */
export const CHANGES_KEPT_MS = 30 * 86_400_000;

async function fetchRows(clusterId: string, params: ChangeListParams, signal: AbortSignal): Promise<ChangeRowsResponse> {
  return withFields((await getChanges(clusterId, params, signal)).data, "rows");
}

export function changesQuery(clusterId: string, params: ChangeListParams = {}) {
  return queryOptions({
    queryKey: changeKeys.list(clusterId, params),
    queryFn: ({ signal }) => fetchRows(clusterId, params, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 按天分段的一页；要了分段却没给（可有可无的一项，类型上认不出）按没取到处理 */
async function fetchDays(clusterId: string, params: ChangeListParams, signal: AbortSignal): Promise<ChangeRowsResponse & { days: ChangeDay[] }> {
  const { data } = await getChanges(clusterId, { ...params, by_day: "true" }, signal);
  if (!data.days) throw new UnreadableResponse("changes response has no days");
  return { ...data, days: data.days };
}

/** 全集群的变更页：按看的人的时区分天，时间窗固定（调用方给 from / to），按后端给的 nextOffset 往前翻，一天不分在两页里 */
export function changesPagesQuery(clusterId: string, params: Omit<ChangeListParams, "offset" | "by_day"> & { tz: string }) {
  return infiniteQueryOptions({
    queryKey: changeKeys.pages(clusterId, params),
    queryFn: ({ signal, pageParam }) => fetchDays(clusterId, { ...params, offset: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last) => last.nextOffset ?? undefined,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}
