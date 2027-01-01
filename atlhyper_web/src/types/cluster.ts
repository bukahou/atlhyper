/**
 * 集群相关类型定义
 */

import type { components } from "./api.gen";
import type { ListCollection } from "@/api/list-collection";

type ApiSchemas = components["schemas"];

// 集群信息（Master V2 使用 camelCase）
export interface ClusterInfo {
  clusterId: string;
  status: string;
  lastSeen: string;
  nodeCount: number;
  podCount: number;
  otelAvailable: boolean;
}

/** K8s 资源状态的显示等级（后端判定，状态徽章只按它上色） */
type StatusLevel = "success" | "warning" | "error" | "info" | "default";

// Pod 列表项 - 匹配后端 model.PodItem
/** PodItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type PodItem = import("@/types/api.gen").components["schemas"]["K8sPodItem"];

/** DeploymentItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type DeploymentItem = import("@/types/api.gen").components["schemas"]["K8sDeploymentItem"];

// Service 列表项 - 匹配后端 API 返回格式
/** ServiceItem：列表接口返回的一行，类型由 api/openapi.yaml 生成（字段改动只改后端与规格） */
export type ServiceItem = import("@/types/api.gen").components["schemas"]["K8sServiceItem"];

// Namespace 列表项 - 匹配后端 API 返回格式
export interface NamespaceItem {
  name: string;
  status: string;
  statusLevel: StatusLevel;
  podCount: number;
  labelCount: number;
  annotationCount: number;
  createdAt: string;
}

// ConfigMap 列表项 —— 字段与 GET /api/v2/configmaps 的返回一致。
// 列表只带键名；键值内容经指令通道单独读取，这里没有大小信息。
export interface ConfigMapDTO {
  name: string;
  namespace: string;
  uid?: string;
  createdAt?: string;
  immutable?: boolean;
  labels?: Record<string, string>;
  dataKeys?: string[]; // 只有键名，不含值
}

// Secret DTO - 匹配后端 model/cluster.Secret
export interface SecretDTO {
  name: string;
  namespace: string;
  uid?: string;
  createdAt?: string;
  age?: string;
  type: string; // Opaque, kubernetes.io/tls, etc.
  dataKeys?: string[]; // 只有键名，不含值
}

// Ingress 列表项 - 匹配后端 model.IngressItem
export interface IngressItem {
  name: string;
  namespace: string;
  host: string;
  /** 后端判的状态（颜色 + 代码） */
  status: { tone: "ok" | "warn" | "crit" | "unknown"; code: string };
  path: string;
  serviceName: string;
  servicePort: string;
  tls: boolean;
  createdAt: string;
}

// 事件（listEvents）：类型由 api/openapi.yaml 生成（types/api.gen.ts）
export type EventLog = ApiSchemas["EventLog"];

// 事件统计卡片（随事件列表一起返回）
type EventCards = ApiSchemas["EventCards"];

// 事件概览响应
export interface EventOverview {
  cards: EventCards;
  rows: EventLog[];
  /** 分页前符合条件的条数（rows 只是最新的一页） */
  total: number;
  /** 实时事件这一轮采没采到（与资源列表同一个结构） */
  collection?: ListCollection;
}
