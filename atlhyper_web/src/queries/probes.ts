/**
 * 外部探测的取数与改配置（SLO 页「从外面看」）。看要 slo.read（访客也有）；改配置要 slo.manage（由调用方判断）。
 * 探测每 30 秒一轮，列表按「慢」的节奏刷新；后端另有短缓存。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { confirmProbeOutside, getProbeSeries, listProbeConfig, listProbes, setProbeConfig, type ProbeConfigInput } from "@/api/probes";
import { REFRESH } from "./refresh";
import { environmentKeys, probeKeys } from "./keys";

export function probesQuery(clusterId: string) {
  return queryOptions({
    queryKey: probeKeys.list(clusterId),
    queryFn: ({ signal }) => listProbes(clusterId, signal),
    refetchInterval: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 选中一个域名时才取它的曲线；window 由顶栏的时间换成后端认的几档 */
export function probeSeriesQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: [...probeKeys.list(clusterId), "series", host, window] as const,
    queryFn: ({ signal }) => getProbeSeries(clusterId, host, window, signal),
    refetchInterval: REFRESH.slow,
    enabled: clusterId !== "" && host !== "",
  });
}

/** 编辑弹窗打开时才取 */
export function probeConfigQuery(clusterId: string, enabled: boolean) {
  return queryOptions({
    queryKey: probeKeys.config(clusterId),
    queryFn: ({ signal }) => listProbeConfig(clusterId, signal),
    enabled: enabled && clusterId !== "",
  });
}

/** 从外面打得开（或撤回）；成功后重取列表与环境体检：状态随之重判 */
export function confirmProbeOutsideMutation() {
  return mutationOptions({
    mutationFn: ({ host, clusterId, reachable }: { host: string; clusterId: string; reachable: boolean }) => confirmProbeOutside(host, { clusterId, reachable }),
    onSuccess: (_v, { clusterId }, _onMutateResult, context) =>
      Promise.all([
        context.client.invalidateQueries({ queryKey: probeKeys.list(clusterId) }),
        context.client.invalidateQueries({ queryKey: environmentKeys.all }),
      ]),
  });
}

/** 改一个域名的配置；成功后重取配置与列表（路径、期望变了，状态随之重判） */
export function setProbeConfigMutation() {
  return mutationOptions({
    mutationFn: ({ host, input }: { host: string; input: ProbeConfigInput }) => setProbeConfig(host, input),
    onSuccess: (_v, { input }, _onMutateResult, context) =>
      Promise.all([
        context.client.invalidateQueries({ queryKey: probeKeys.config(input.clusterId) }),
        context.client.invalidateQueries({ queryKey: probeKeys.list(input.clusterId) }),
      ]),
  });
}
