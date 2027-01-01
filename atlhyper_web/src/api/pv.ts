/**
 * PersistentVolume API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import { get } from "./request";
import type { CollectedList } from "./list-collection";

// ============================================================
// 类型定义（匹配后端 model 响应）
// ============================================================

export interface PVItem {
  name: string;
  capacity: string;
  phase: string;
  /** 后端判的状态（颜色 + 代码） */
  status: { tone: "ok" | "warn" | "crit" | "unknown"; code: string };
  storageClass: string;
  accessModes: string[];
  reclaimPolicy: string;
  createdAt: string;
  age: string;
}

// ============================================================
// 响应类型（内部使用）
// ============================================================

type ListResponse<T> = CollectedList<T>;

// ============================================================
// API Functions
// ============================================================

export function getPVList(params: { cluster_id: string }, signal?: AbortSignal) {
  return get<ListResponse<PVItem>>("/api/v2/pvs", params, signal);
}
