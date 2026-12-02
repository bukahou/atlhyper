/**
 * Service API
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { ServiceItem } from "@/types/cluster";

// ============================================================
// 查询参数类型
// ============================================================

interface ServiceListParams {
  cluster_id: string;
  namespace?: string;
  limit?: number;
  offset?: number;
}

// ============================================================
// 响应类型（后端返回扁平结构）
// ============================================================

interface ServiceListResponse {
  message: string;
  data: ServiceItem[];
  total: number;
}

// ============================================================
// API 方法
// ============================================================

/**
 * 获取 Service 列表
 * GET /api/v2/services?cluster_id=xxx&namespace=xxx
 */
export function getServiceList(params: ServiceListParams, signal?: AbortSignal) {
  return get<ServiceListResponse>("/api/v2/services", params, signal);
}
