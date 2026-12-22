/**
 * 服务详情「运行时」页签的取数（时间范围跟顶栏）。应用一般 15 秒报一次，按「慢」的一档刷新。
 */
import { queryOptions } from "@tanstack/react-query";
import { getServiceRuntime } from "@/api/runtime";
import { REFRESH } from "./refresh";
import { runtimeKeys } from "./keys";
import type { WindowRange } from "./window-range";
import { withFields } from "@/lib/unreadable";

export function serviceRuntimeQuery(clusterId: string, namespace: string, service: string, range: WindowRange, env?: string) {
  return queryOptions({
    queryKey: runtimeKeys.service(clusterId, namespace, service, range.key, env),
    queryFn: async ({ signal }) => withFields(await getServiceRuntime(clusterId, namespace, service, range.resolve(), env, signal), "instrumented"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && namespace !== "" && service !== "",
  });
}
