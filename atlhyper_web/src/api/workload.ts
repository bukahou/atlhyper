/**
 * Workload API (StatefulSet & DaemonSet)
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import type { paths } from "@/types/api.gen";
import type { CommandResponse, OpsTargetRequest } from "./commands";
import { post } from "./request";

// ============================================================
// 写操作（需要 Operator 权限）
// ============================================================

/** 能在资源页重启的 Deployment 以外的工作负载 */
export type RestartableWorkload = "statefulset" | "daemonset";

const RESTART_PATH = {
  statefulset: "/api/v2/ops/statefulsets/restart",
  daemonset: "/api/v2/ops/daemonsets/restart",
} as const satisfies Record<RestartableWorkload, keyof paths>;

/**
 * StatefulSet / DaemonSet 滚动重启（与 Deployment 同一个重启指令）
 * POST /api/v2/ops/statefulsets/restart、/api/v2/ops/daemonsets/restart
 */
export function restartWorkload(kind: RestartableWorkload, data: { ClusterID: string; Namespace: string; Name: string }) {
  return post<CommandResponse>(RESTART_PATH[kind], {
    clusterId: data.ClusterID,
    namespace: data.Namespace,
    name: data.Name,
  } satisfies OpsTargetRequest);
}
