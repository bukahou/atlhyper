/**
 * 集群底层的取数描述
 */
import { queryOptions } from "@tanstack/react-query";
import { getPlatformHealth } from "@/api/platform";
import { metricsKeys } from "./keys";
import { REFRESH } from "./refresh";

export function platformHealthQuery(clusterId: string) {
  return queryOptions({
    queryKey: metricsKeys.platform(clusterId),
    queryFn: async ({ signal }) => (await getPlatformHealth(clusterId, signal)).data.data,
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}
