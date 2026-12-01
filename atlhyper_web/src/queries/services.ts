/**
 * 服务列表（新界面）。直接调 api/ 并解包；按默认档轮询，没有集群时不启用。
 */
import { queryOptions } from "@tanstack/react-query";
import { getServiceRows } from "@/api/observe-services";
import { serviceKeys } from "./keys-ui";
import { REFRESH } from "./refresh";

export function serviceRowsQuery(clusterId: string) {
  return queryOptions({
    queryKey: serviceKeys.list(clusterId),
    queryFn: async ({ signal }) => (await getServiceRows(clusterId, signal)).data,
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}
