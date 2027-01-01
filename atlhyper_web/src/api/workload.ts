/**
 * Workload API (StatefulSet & DaemonSet)
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import type { paths } from "@/types/api.gen";
import type { CommandResponse, OpsTargetRequest } from "./commands";
import { get, post } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 列表项类型（从 API 嵌套结构中提取 summary 字段）
// ============================================================

/** DaemonSetListItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type DaemonSetListItem = import("@/types/api.gen").components["schemas"]["K8sDaemonSetItem"];

/** StatefulSetListItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type StatefulSetListItem = import("@/types/api.gen").components["schemas"]["K8sStatefulSetItem"];

// ============================================================
// 响应类型
// ============================================================

interface ListParams {
  cluster_id: string;
  namespace?: string;
}

type StatefulSetListResponse = CollectedList<StatefulSetListItem>;

type DaemonSetListResponse = CollectedList<DaemonSetListItem>;

// ============================================================
// StatefulSet API
// ============================================================

/**
 * 获取 StatefulSet 列表
 */
export function getStatefulSetList(params: ListParams, signal?: AbortSignal) {
  return get<StatefulSetListResponse>("/api/v2/statefulsets", params, signal);
}

// ============================================================
// DaemonSet API
// ============================================================

/**
 * 获取 DaemonSet 列表
 */
export function getDaemonSetList(params: ListParams, signal?: AbortSignal) {
  return get<DaemonSetListResponse>("/api/v2/daemonsets", params, signal);
}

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
