import type { RowStatus } from "@/types/cluster";
/**
 * Workload API (StatefulSet & DaemonSet)
 *
 * 后端已完成 model_v3 → model 扁平化转换，前端直接使用
 */

import { get } from "./request";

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

export interface DaemonSetListItem {
  name: string;
  namespace: string;
  desired: number;
  current: number;
  ready: number;
  available: number;
  misscheduled: number;
  createdAt: string;
  age: string;
  /** 新界面资源清单：就绪「3 / 3」、上次更新（RFC 3339）、状态、第一个容器的镜像 */
  readyText: string;
  updatedAt: string;
  status: RowStatus;
  image: string;
}

export interface StatefulSetListItem {
  name: string;
  namespace: string;
  replicas: number;
  ready: number;
  current: number;
  updated: number;
  available: number;
  createdAt: string;
  age: string;
  serviceName: string;
  /** 新界面资源清单：就绪「3 / 3」、上次更新（RFC 3339）、状态、第一个容器的镜像 */
  readyText: string;
  updatedAt: string;
  status: RowStatus;
  image: string;
  /** 每个实例申请的存储，如「data 20Gi」；没有时为空串 */
  storage: string;
}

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

/**
 * 获取 StatefulSet 详情
 */
export async function getStatefulSetDetail(data: { ClusterID: string; Namespace: string; Name: string }, signal?: AbortSignal) {
  return get<{ message: string; data: StatefulSetDetail }>(
    `/api/v2/statefulsets/${encodeURIComponent(data.Name)}`,
    {
      cluster_id: data.ClusterID,
      namespace: data.Namespace,
    },
    signal,
  );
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

/**
 * 获取 DaemonSet 详情
 */
export async function getDaemonSetDetail(data: { ClusterID: string; Namespace: string; Name: string }, signal?: AbortSignal) {
  return get<{ message: string; data: DaemonSetDetail }>(
    `/api/v2/daemonsets/${encodeURIComponent(data.Name)}`,
    {
      cluster_id: data.ClusterID,
      namespace: data.Namespace,
    },
    signal,
  );
}

