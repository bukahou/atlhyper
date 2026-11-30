/**
 * 信号新鲜度的取数描述
 *
 * 四个观测页（Metrics / APM / Logs / SLO）各看其中一个信号，但接口一次返回全部信号，
 * 所以共用同一份查询：同一个集群只请求一份，页面间切换直接用缓存。
 * 直接调 api/ 并解包，没有演示数据（演示数据是编的，谈新鲜度没有意义）。
 */
import { queryOptions } from "@tanstack/react-query";
import * as observeApi from "@/api/observe-metrics";
import { observeKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 各信号的数据新鲜度。变化很慢，一分钟一次足够，不跟着页面数据的刷新频率走 */
export function signalFreshnessQuery(clusterId: string) {
  return queryOptions({
    queryKey: observeKeys.signalFreshness(clusterId),
    queryFn: async ({ signal }) => (await observeApi.getSignalFreshness(clusterId, signal)).data.data ?? null,
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}
