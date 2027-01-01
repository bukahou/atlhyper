/**
 * NetworkPolicy API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 类型定义（匹配后端 model 响应）
// ============================================================

export interface NetworkPolicyItem {
  name: string;
  namespace: string;
  podSelector: string;
  policyTypes: string[];
  ingressRuleCount: number;
  egressRuleCount: number;
  createdAt: string;
  age: string;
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

export function getNetworkPolicyList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<NetworkPolicyItem>>("/api/v2/network-policies", params, signal);
}
