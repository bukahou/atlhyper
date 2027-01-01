/**
 * Ingress API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换（含行展开），前端直接使用
 */

import { get } from "./request";
import type { IngressItem } from "@/types/cluster";
import type { CollectedList } from "./list-collection";

// ============================================================
// 查询参数类型
// ============================================================

interface IngressListParams {
  cluster_id: string;
  namespace?: string;
  limit?: number;
  offset?: number;
}

// ============================================================
// 响应类型（后端返回已展开的扁平行）
// ============================================================

type IngressListResponse = CollectedList<IngressItem>;

// ============================================================
// API 方法
// ============================================================

/**
 * 获取 Ingress 列表（已按 host×path 展开为多行）
 * GET /api/v2/ingresses?cluster_id=xxx&namespace=xxx
 */
export function getIngressList(params: IngressListParams, signal?: AbortSignal) {
  return get<IngressListResponse>("/api/v2/ingresses", params, signal);
}
