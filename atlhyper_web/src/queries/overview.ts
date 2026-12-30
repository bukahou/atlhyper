/** 总览上的两张表。应用跟着快照的链路数据走，机器和节点页同一档 */
import { queryOptions } from "@tanstack/react-query";
import { getHomeApps, getHomeMachines } from "@/api/overview";
import { withFields } from "@/lib/unreadable";
import { overviewKeys } from "./keys-ui";
import { REFRESH } from "./refresh";

export function homeAppsQuery(clusterId: string) {
  return queryOptions({
    queryKey: overviewKeys.apps(clusterId),
    queryFn: async ({ signal }) => withFields((await getHomeApps(clusterId, signal)).data, "apps"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function homeMachinesQuery(clusterId: string) {
  return queryOptions({
    queryKey: overviewKeys.machines(clusterId),
    queryFn: async ({ signal }) => withFields((await getHomeMachines(clusterId, signal)).data, "machines"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}
