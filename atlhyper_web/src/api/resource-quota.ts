/**
 * ResourceQuota API
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 类型定义（匹配后端 model 响应）
// ============================================================

export interface ResourceQuotaItem {
  /** 后端判的状态（颜色 + 代码） */
  status: { tone: "ok" | "warn" | "crit" | "unknown"; code: string };
  /** 每一项的已用 / 上限与占比（占比高的在前；读不懂时 ratio 为 null） */
  usage: { resource: string; used: string; hard: string; ratio: number | null }[];
  name: string;
  namespace: string;
  scopes?: string[];
  /** 没写为不给 */
  hard?: Record<string, string>;
  used?: Record<string, string>;
  createdAt: string;
  age: string;
}

export interface ResourceQuotaDetail {
  name: string;
  namespace: string;
  scopes?: string[];
  hard: Record<string, string>;
  used: Record<string, string>;
  createdAt: string;
  age: string;
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
}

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

export function getResourceQuotaList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<ResourceQuotaItem>>("/api/v2/resource-quotas", params, signal);
}
