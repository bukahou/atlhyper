/**
 * 外部探测的取数与改配置（SLO 页「从外面看」）。看要 slo.read（访客也有）；改配置要 slo.manage（由调用方判断）。
 * 探测每 30 秒一轮，列表按「慢」的节奏刷新；后端另有短缓存。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getProbeSeries, listProbeConfig, listProbes, setProbeConfig, type ProbeConfigInput } from "@/api/probes";
import { REFRESH } from "./refresh";
import { probeKeys } from "./keys";

export function probesQuery(clusterId: string) {
  return queryOptions({
    queryKey: probeKeys.list(clusterId),
    queryFn: ({ signal }) => listProbes(clusterId, signal),
    refetchInterval: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 一个域名的曲线（window：1h / 6h / 24h / 7d） */
export function probeSeriesQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: probeKeys.series(clusterId, host, window),
    queryFn: ({ signal }) => getProbeSeries(clusterId, host, window, signal),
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
