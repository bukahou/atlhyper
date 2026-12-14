/**
 * PersistentVolumeClaim API
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 类型定义（匹配后端 model 响应）
// ============================================================

export interface PVCItem {
  name: string;
  namespace: string;
  phase: string;
  /** 后端判的状态（颜色 + 代码） */
  status: { tone: "ok" | "warn" | "crit" | "unknown"; code: string };
  volumeName: string;
  storageClass: string;
  accessModes: string[];
  requestedCapacity: string;
  actualCapacity: string;
  createdAt: string;
  age: string;
}

export interface PVCDetail {
  name: string;
  namespace: string;
  uid: string;
  phase: string;
  volumeName: string;
  storageClass: string;
  accessModes: string[];
  requestedCapacity: string;
  actualCapacity: string;
  volumeMode?: string;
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

export function getPVCList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<PVCItem>>("/api/v2/pvcs", params, signal);
}
