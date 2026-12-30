/**
 * 变更时间线（资源抽屉、服务详情「最近的变更」）。直接调 api/ 并解包。
 */
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { getChanges, type ChangeDay, type ChangeListParams, type ChangeRowsResponse } from "@/api/changes";
import { UnreadableResponse } from "@/lib/unreadable";
import { changeKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 换版那一会儿页面先更新：旧版主控回的是逐条的列表，没有合好的行。算没取到，等它换完自动重取 */
async function fetchRows(clusterId: string, params: ChangeListParams, signal: AbortSignal): Promise<ChangeRowsResponse> {
  const { data } = await getChanges(clusterId, params, signal);
  if (!Array.isArray(data.rows)) throw new UnreadableResponse("changes response has no rows");
  return data;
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

/** 按天分段的一页；旧版主控不分段，算没取到，等它换完自动重取 */
async function fetchDays(clusterId: string, params: ChangeListParams, signal: AbortSignal): Promise<ChangeRowsResponse & { days: ChangeDay[] }> {
  const { data } = await getChanges(clusterId, { ...params, by_day: "true" }, signal);
  if (!Array.isArray(data.days)) throw new UnreadableResponse("changes response has no days");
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
