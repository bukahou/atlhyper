/**
 * CronJob API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 类型定义（匹配后端 model 响应）
// ============================================================

/** CronJobItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type CronJobItem = import("@/types/api.gen").components["schemas"]["K8sCronJobItem"];

// ============================================================
// 响应类型（内部使用）
// ============================================================

type ListResponse<T> = CollectedList<T>;

// ============================================================
// API 查询参数（内部使用）
// ============================================================

interface ClusterResourceParams {
  cluster_id: string;
  namespace?: string;
}

// ============================================================
// API Functions
// ============================================================

export function getCronJobList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<CronJobItem>>("/api/v2/cronjobs", params, signal);
}
