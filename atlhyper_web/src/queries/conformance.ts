/**
 * 接入体检的取数：结果每 10 分钟更新一次，按「分钟」一档刷新。
 */
import { queryOptions } from "@tanstack/react-query";
import { getConformanceList, getServiceConformance } from "@/api/conformance";
import { REFRESH } from "./refresh";
import { conformanceKeys } from "./keys";

export function serviceConformanceQuery(clusterId: string, namespace: string, name: string, env?: string) {
  return queryOptions({
    queryKey: conformanceKeys.service(clusterId, namespace, name, env),
    queryFn: ({ signal }) => getServiceConformance(clusterId, namespace, name, env, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}

export function conformanceListQuery(clusterId: string) {
  return queryOptions({
    queryKey: conformanceKeys.list(clusterId),
    queryFn: ({ signal }) => getConformanceList(clusterId, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}
