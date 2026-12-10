/**
 * Workload API (StatefulSet & DaemonSet)
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import type { paths } from "@/types/api.gen";
import type { CommandResponse, OpsTargetRequest } from "./commands";
import { get, post } from "./request";

// ============================================================
// 嵌套子结构类型（匹配 model_v3 JSON 结构）
// ============================================================

interface WorkloadRollout {
  phase: string;
  message?: string;
  badges?: string[];
}

interface WorkloadCondition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  lastUpdateTime?: string;
  lastTransitionTime?: string;
}

interface UpdateStrategy {
  type?: string;
  partition?: number;
  maxUnavailable?: string;
  maxSurge?: string;
}

interface ContainerPort {
  name?: string;
  containerPort: number;
  protocol?: string;
}

interface Probe {
  type: string;
  path?: string;
  port?: number;
  command?: string;
}

interface ContainerDetail {
  name: string;
  image: string;
  imagePullPolicy?: string;
  ports?: ContainerPort[];
  requests?: Record<string, string>;
  limits?: Record<string, string>;
  livenessProbe?: Probe;
  readinessProbe?: Probe;
  startupProbe?: Probe;
}

interface VolumeSpec {
  name: string;
  type: string;
  source?: string;
}

interface Toleration {
  key?: string;
  operator?: string;
  value?: string;
  effect?: string;
}

interface PodTemplate {
  containers: ContainerDetail[];
  volumes?: VolumeSpec[];
  nodeSelector?: Record<string, string>;
  tolerations?: Toleration[];
}

// StatefulSet 专用

interface PVCRetentionPolicy {
  whenDeleted?: string;
  whenScaled?: string;
}

interface VolumeClaimTemplate {
  name: string;
  accessModes?: string[];
  storageClass?: string;
  storage?: string;
}

interface StatefulSetSpec {
  podManagementPolicy?: string;
  updateStrategy?: UpdateStrategy;
  minReadySeconds?: number;
  revisionHistoryLimit?: number;
  persistentVolumeClaimRetentionPolicy?: PVCRetentionPolicy;
  volumeClaimTemplates?: VolumeClaimTemplate[];
}

interface StatefulSetStatus {
  currentRevision?: string;
  updateRevision?: string;
}

// DaemonSet 专用

interface DaemonSetSpec {
  updateStrategy?: UpdateStrategy;
  minReadySeconds?: number;
  revisionHistoryLimit?: number;
}

// ============================================================
// 导出类型（供组件使用）
// ============================================================

export interface StatefulSetDetail {
  // 扁平顶层（从 summary 提取）
  name: string;
  namespace: string;
  replicas: number;
  ready: number;
  current: number;
  updated: number;
  available: number;
  createdAt: string;
  age: string;
  serviceName?: string;
  selector?: string;

  // 嵌套子结构（后端透传 model_v3 原始结构）
  spec: StatefulSetSpec;
  template?: PodTemplate;
  status: StatefulSetStatus;
  conditions?: WorkloadCondition[];
  rollout?: WorkloadRollout;

  // 元数据
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
}

export interface DaemonSetDetail {
  // 扁平顶层（从 summary 提取，字段已重命名）
  name: string;
  namespace: string;
  desired: number;
  current: number;
  ready: number;
  available: number;
  unavailable: number;
  misscheduled: number;
  updatedScheduled: number;
  createdAt: string;
  age: string;
  selector?: string;

  // 嵌套子结构（后端透传 model_v3 原始结构）
  spec: DaemonSetSpec;
  template?: PodTemplate;
  conditions?: WorkloadCondition[];
  rollout?: WorkloadRollout;

  // 元数据
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
}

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

interface StatefulSetListResponse {
  message: string;
  data: StatefulSetListItem[];
  total: number;
}

interface DaemonSetListResponse {
  message: string;
  data: DaemonSetListItem[];
  total: number;
}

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
