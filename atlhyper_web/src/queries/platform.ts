/**
 * 集群底层的取数描述。
 * 旧版主控没有这个接口（404）：给 null，页面写明，不当成取数失败。
 */
import { queryOptions } from "@tanstack/react-query";
import { getPlatformHealth } from "@/api/platform";
import { isNotFound } from "@/lib/view-error";
import { metricsKeys } from "./keys";
import { REFRESH } from "./refresh";

export function platformHealthQuery(clusterId: string) {
  return queryOptions({
    queryKey: metricsKeys.platform(clusterId),
    queryFn: async ({ signal }) => {
      try {
        return (await getPlatformHealth(clusterId, signal)).data.data;
      } catch (error) {
        if (isNotFound(error)) return null;
        throw error;
      }
    },
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}
