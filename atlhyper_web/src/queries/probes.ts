/**
 * 从外面打开的曲线与改探测（SLO 页右边）。看要 slo.read（访客也有）；改要 slo.manage（由调用方判断）。
 * 各网址现在的状态随 SLO 页那张表一起取（observe-slo.ts），改了之后一起重取。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { confirmProbeOutside, getProbeSeries, listProbeConfig, setProbeConfig, type ProbeConfigInput } from "@/api/probes";
import { REFRESH } from "./refresh";
import { environmentKeys, probeKeys, sloKeys } from "./keys";
import { insightKeys } from "./keys-ui";

/** 点开走势时才取；window 由顶栏的时间换成后端认的几档 */
export function probeSeriesQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: probeKeys.series(clusterId, host, window),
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
    onSuccess: (_v, _input, _onMutateResult, context) =>
      Promise.all([
        context.client.invalidateQueries({ queryKey: sloKeys.all }),
        context.client.invalidateQueries({ queryKey: [...insightKeys.all, "slo"] }),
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
        context.client.invalidateQueries({ queryKey: sloKeys.all }),
      ]),
  });
}
