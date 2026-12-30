/**
 * 接入体检的取数：结果按 Agent 的自查周期更新（周期由后端随结果给），按「分钟」一档刷新。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getConformanceList, getServiceConformance, recheckServiceConformance } from "@/api/conformance";
import { REFRESH } from "./refresh";
import { conformanceKeys } from "./keys";
import { withFields } from "@/lib/unreadable";

export function serviceConformanceQuery(clusterId: string, namespace: string, name: string, env?: string) {
  return queryOptions({
    queryKey: conformanceKeys.service(clusterId, namespace, name, env),
    queryFn: async ({ signal }) => withFields(await getServiceConformance(clusterId, namespace, name, env, signal), "status", "limits"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}

export function conformanceListQuery(clusterId: string) {
  return queryOptions({
    queryKey: conformanceKeys.list(clusterId),
    queryFn: async ({ signal }) => withFields(await getConformanceList(clusterId, signal), "status", "rows", "complete", "keys"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

export interface ConformanceRecheckTarget {
  clusterId: string;
  namespace: string;
  name: string;
  env?: string;
}

/**
 * 立刻重查：成功后把结果放进这个服务的体检卡（与卡同一个键）。
 * ⛔ 不在这里让卡重取：Agent 的下一份快照进来之前，主控读到的还是上一次的；之后（主控记下了现查的）定时重取读到的就是现查的结果与时刻。
 */
export function recheckConformanceMutation() {
  return mutationOptions({
    mutationFn: (t: ConformanceRecheckTarget) => recheckServiceConformance(t.clusterId, t.namespace, t.name, t.env),
    onSuccess: (view, t, _onMutateResult, context) => {
      context.client.setQueryData(conformanceKeys.service(t.clusterId, t.namespace, t.name, t.env), view);
    },
  });
}
