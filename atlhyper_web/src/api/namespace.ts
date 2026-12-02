/**
 * Namespace API
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import { get, post } from "./request";
import type { OpsTargetRequest } from "./commands";
import type { components } from "@/types/api.gen";
import type { ConfigMapDTO, SecretDTO, NamespaceItem } from "@/types/cluster";

// ============================================================
// 查询参数类型
// ============================================================

interface NamespaceListParams {
  cluster_id: string;
  limit?: number;
  offset?: number;
}

interface ConfigMapListParams {
  cluster_id: string;
  namespace: string;
  limit?: number;
  offset?: number;
}

// ============================================================
// 响应类型（后端返回扁平结构）
// ============================================================

interface NamespaceListResponse {
  message: string;
  data: NamespaceItem[];
  total: number;
}

interface ConfigMapListResponse {
  message: string;
  data: ConfigMapDTO[];
  total: number;
}

// ============================================================
// API 方法
// ============================================================

/**
 * 获取 Namespace 列表
 * GET /api/v2/namespaces?cluster_id=xxx
 */
export function getNamespaceList(params: NamespaceListParams, signal?: AbortSignal) {
  return get<NamespaceListResponse>("/api/v2/namespaces", params, signal);
}

/**
 * 获取 ConfigMap 列表
 * GET /api/v2/configmaps?cluster_id=xxx&namespace=xxx
 */
export function getConfigMapList(params: ConfigMapListParams, signal?: AbortSignal) {
  return get<ConfigMapListResponse>("/api/v2/configmaps", params, signal);
}

// ============================================================
// Secret 列表 (需要 Operator 权限)
// ============================================================

interface SecretListResponse {
  message: string;
  data: SecretDTO[];
  total: number;
}

/**
 * 获取 Secret 列表
 * GET /api/v2/secrets?cluster_id=xxx&namespace=xxx
 * 需要 Operator 权限 (role >= 2)
 */
export function getSecretList(params: { cluster_id: string; namespace: string }, signal?: AbortSignal) {
  return get<SecretListResponse>("/api/v2/secrets", params, signal);
}

// ============================================================
// ConfigMap/Secret 数据获取 (需要 Operator 权限)
// ============================================================

/** 键 → 值（Secret 为解码后的明文）；后端已解开，没有键时为空对象 */
type KeyValuesResponse = components["schemas"]["OpsKeyValuesResponse"];

/**
 * 获取 ConfigMap 数据内容
 * POST /api/v2/ops/configmaps/data
 * 需要 Operator 权限 (role >= 2)
 */
export async function getConfigMapData(
  data: { ClusterID: string; Namespace: string; Name: string },
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  const res = await post<KeyValuesResponse>(
    "/api/v2/ops/configmaps/data",
    { clusterId: data.ClusterID, namespace: data.Namespace, name: data.Name } satisfies OpsTargetRequest,
    signal,
  );
  return res.data.data;
}

/**
 * 获取 Secret 数据内容
 * POST /api/v2/ops/secrets/data
 * 需要 Operator 权限 (role >= 2)
 */
export async function getSecretData(
  data: { ClusterID: string; Namespace: string; Name: string },
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  const res = await post<KeyValuesResponse>(
    "/api/v2/ops/secrets/data",
    { clusterId: data.ClusterID, namespace: data.Namespace, name: data.Name } satisfies OpsTargetRequest,
    signal,
  );
  return res.data.data;
}
