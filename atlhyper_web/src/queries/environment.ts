/**
 * 环境体检的取数。Station 一分钟认一次环境，刷得更勤也看不到新东西。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { dismissEnvironmentNotice, getEnvironmentBrief, getEnvironmentCheck, listEnvironmentClusters } from "@/api/environment";
import { withFields } from "@/lib/unreadable";
import type { EnvironmentKey } from "@/types/environment";
import { environmentKeys } from "./keys";
import { REFRESH } from "./refresh";

export function environmentCheckQuery(clusterId: string) {
  return queryOptions({
    queryKey: environmentKeys.check(clusterId),
    queryFn: async ({ signal }) => withFields(await getEnvironmentCheck(clusterId, signal), "summary", "todo", "attention", "fine", "absent", "unknown"),
    refetchInterval: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

/** 总览那一条、几页空着时的原因共用这一份 */
export function environmentBriefQuery(clusterId: string) {
  return queryOptions({
    queryKey: environmentKeys.brief(clusterId),
    queryFn: async ({ signal }) => withFields(await getEnvironmentBrief(clusterId, signal), "reasons"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

export function environmentClustersQuery(enabled: boolean) {
  return queryOptions({
    queryKey: environmentKeys.clusters(),
    queryFn: async ({ signal }) => withFields(await listEnvironmentClusters(signal), "clusters").clusters,
    refetchInterval: REFRESH.minute,
    enabled,
  });
}

/** 先不管；成功后重取那一条 */
export function dismissEnvironmentMutation() {
  return mutationOptions({
    mutationFn: ({ clusterId, items }: { clusterId: string; items: EnvironmentKey[] }) => dismissEnvironmentNotice(clusterId, items),
    onSuccess: (_v, { clusterId }, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: environmentKeys.brief(clusterId) }),
  });
}
