/**
 * Pod API
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import type { CommandResponse, OpsTargetRequest } from "./commands";
import type { components } from "@/types/api.gen";
import { get, post } from "./request";
import type { PodItem } from "@/types/cluster";

// ============================================================
// 查询参数类型
// ============================================================

interface PodListParams {
  cluster_id: string;
  namespace?: string;
  node?: string;
  phase?: string;
  /** memory = 按当前内存用量从高到低（后端排） */
  sort?: "memory";
  limit?: number;
  offset?: number;
}

// ============================================================
// 响应类型（后端返回扁平结构）
// ============================================================

interface PodListResponse {
  message: string;
  data: PodItem[];
  total: number;
}

// ============================================================
// API 方法
// ============================================================

/**
 * 获取 Pod 列表
 * GET /api/v2/pods?cluster_id=xxx&namespace=xxx
 */
export function getPodList(params: PodListParams, signal?: AbortSignal) {
  return get<PodListResponse>("/api/v2/pods", params, signal);
}

/**
 * 获取 Pod 日志（需要 Operator 权限）
 * POST /api/v2/ops/pods/logs
 */
/** 日志与这次实际读的是哪个容器；containers 主容器在前，restarts 为 0 的没有「上一次运行」 */
export type PodLogsView = components["schemas"]["OpsPodLogsView"];

type PodLogsResponse = components["schemas"]["OpsPodLogsResponse"];

export function getPodLogs(data: {
  ClusterID: string;
  Namespace: string;
  Pod: string;
  Container?: string;
  TailLines?: number;
  Previous?: boolean;
}, signal?: AbortSignal) {
  return post<PodLogsResponse>(
    "/api/v2/ops/pods/logs",
    {
      clusterId: data.ClusterID,
      namespace: data.Namespace,
      name: data.Pod,
      container: data.Container,
      tailLines: data.TailLines,
      previous: data.Previous || undefined,
    } satisfies components["schemas"]["OpsPodLogsRequest"],
    signal,
  );
}

/**
 * 重启 Pod（需要 Operator 权限）
 * POST /api/v2/ops/pods/restart
 */

export function restartPod(data: {
  ClusterID: string;
  Namespace: string;
  Pod: string;
}) {
  return post<CommandResponse>("/api/v2/ops/pods/restart", {
    clusterId: data.ClusterID,
    namespace: data.Namespace,
    name: data.Pod,
  } satisfies OpsTargetRequest);
}
