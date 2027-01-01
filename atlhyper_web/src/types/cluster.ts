/**
 * 集群相关类型定义
 */

import type { components } from "./api.gen";
import type { ListCollection } from "@/api/list-collection";

type ApiSchemas = components["schemas"];

export type ClusterInfo = ApiSchemas["AgentClusterInfo"];

// 资源列表的一行：类型由 api/openapi.yaml 生成（字段改动只改后端与规格）
export type PodItem = ApiSchemas["K8sPodItem"];
export type DeploymentItem = ApiSchemas["K8sDeploymentItem"];
export type StatefulSetListItem = ApiSchemas["K8sStatefulSetItem"];
export type DaemonSetListItem = ApiSchemas["K8sDaemonSetItem"];
export type JobItem = ApiSchemas["K8sJobItem"];
export type CronJobItem = ApiSchemas["K8sCronJobItem"];
export type HPAItem = ApiSchemas["K8sHPAItem"];
export type ServiceItem = ApiSchemas["K8sServiceItem"];
/** 已按 host × path 展开，一条规则一行 */
export type IngressItem = ApiSchemas["K8sIngressItem"];
export type GatewayItem = ApiSchemas["K8sGatewayItem"];
export type HTTPRouteItem = ApiSchemas["K8sHTTPRouteItem"];
export type NetworkPolicyItem = ApiSchemas["K8sNetworkPolicyItem"];
export type PVItem = ApiSchemas["K8sPVItem"];
export type PVCItem = ApiSchemas["K8sPVCItem"];
export type ServiceAccountItem = ApiSchemas["K8sServiceAccountItem"];
export type ResourceQuotaItem = ApiSchemas["K8sResourceQuotaItem"];
export type LimitRangeItem = ApiSchemas["K8sLimitRangeItem"];
export type NamespaceItem = ApiSchemas["K8sNamespaceItem"];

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
