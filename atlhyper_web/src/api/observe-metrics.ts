/**
 * Metrics 信号域 API
 */

import { get } from "./request";
import type { ObserveResponse } from "./observe-common";
import type { components } from "@/types/api.gen";
import type { InfraSummary, NodeDetail } from "@/types/node-metrics";
import type { FreshnessResponse } from "@/types/observe";

/** 获取指标汇总 */
export function getMetricsSummary(clusterId: string, signal?: AbortSignal) {
  return get<ObserveResponse<InfraSummary>>("/api/v2/observe/metrics/summary", { cluster_id: clusterId }, signal);
}

/** 节点页那张表：K8s 节点与不在 K8s 里的机器一起，有事的在前 */
export function getMachineRows(clusterId: string, signal?: AbortSignal) {
  return get<components["schemas"]["MachineRows"]>("/api/v2/observe/machines", { cluster_id: clusterId }, signal);
}

/** 单个节点：节点表那一行 + 硬件与系统 */
export function getNodeDetail(clusterId: string, nodeName: string, signal?: AbortSignal) {
  return get<ObserveResponse<NodeDetail>>(`/api/v2/observe/metrics/nodes/${encodeURIComponent(nodeName)}`, { cluster_id: clusterId }, signal);
}

/** 获取各信号的数据新鲜度（用于区分「没有流量」和「采集异常」） */
export function getSignalFreshness(clusterId: string, signal?: AbortSignal) {
  return get<ObserveResponse<FreshnessResponse>>("/api/v2/observe/freshness", { cluster_id: clusterId }, signal);
}
