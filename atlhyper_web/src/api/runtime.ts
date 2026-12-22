/**
 * 服务的运行时（S2）：服务自己上报的运行时指标（协程或线程、内存、回收停顿、连接池），各 Pod 合计。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ServiceRuntime = components["schemas"]["ServiceRuntime"];
export type ServiceRuntimePool = components["schemas"]["ServiceRuntimePool"];
export type RuntimePoint = components["schemas"]["RuntimePoint"];

export async function getServiceRuntime(
  clusterId: string,
  namespace: string,
  service: string,
  window: { from?: string; to?: string },
  env?: string,
  signal?: AbortSignal,
): Promise<ServiceRuntime> {
  const path = `/api/v2/observe/runtime/${encodeURIComponent(namespace)}/${encodeURIComponent(service)}`;
  // env：与服务详情同一个环境（空串 = 未标环境）；不给 = 全部环境
  return (await get<ServiceRuntime>(path, { cluster_id: clusterId, ...window, ...(env !== undefined ? { env } : {}) }, signal)).data;
}
