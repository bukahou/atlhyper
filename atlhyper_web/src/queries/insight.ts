/**
 * 每页顶上那句结论。和那一页的主体数据同权限、同刷新档；集群还没数据时后端 404，页面不显示这一行。
 */
import { queryOptions } from "@tanstack/react-query";
import { getInsight, type InsightScope } from "@/api/insight";
import { insightKeys } from "./keys";
import { REFRESH } from "./refresh";

export function insightQuery(scope: InsightScope, clusterId: string, key = "", enabled = true) {
  return queryOptions({
    queryKey: insightKeys.scope(scope, clusterId, key),
    queryFn: async ({ signal }) => (await getInsight(scope, clusterId, key || undefined, signal)).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "",
  });
}
