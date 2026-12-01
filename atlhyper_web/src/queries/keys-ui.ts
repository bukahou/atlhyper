/**
 * 新界面新增接口的查询键（基础设施、结论句、资源个数、变更时间线）
 */
import type { ChangeListParams } from "@/api/changes";
import type { OpsPreviewTarget } from "@/api/ops-preview";
import type { InsightScope } from "@/api/insight";

export const infraKeys = {
  all: ["infra"] as const,
  summary: (clusterId: string) => ["infra", "summary", { clusterId }] as const,
  nodes: (clusterId: string) => ["infra", "nodes", { clusterId }] as const,
  counts: (clusterId: string) => ["infra", "resource-counts", { clusterId }] as const,
  node: (clusterId: string, nodeName: string) => ["infra", "node", { clusterId, nodeName }] as const,
  nodePods: (clusterId: string, nodeName: string) => ["infra", "node-pods", { clusterId, nodeName }] as const,
};

export const insightKeys = {
  all: ["insight"] as const,
  scope: (scope: InsightScope, clusterId: string, key: string) => ["insight", scope, { clusterId, key }] as const,
  brief: (clusterId: string) => ["insight", "brief", { clusterId }] as const,
};

export const serviceKeys = {
  all: ["services"] as const,
  list: (clusterId: string) => ["services", "list", { clusterId }] as const,
  detail: (clusterId: string, namespace: string, name: string) => ["services", "detail", { clusterId, namespace, name }] as const,
  map: (clusterId: string) => ["services", "map", { clusterId }] as const,
};

export const opsKeys = {
  preview: (clusterId: string, target: OpsPreviewTarget) => ["ops", "preview", { clusterId, ...target }] as const,
};

export const changeKeys = {
  all: ["changes"] as const,
  list: (clusterId: string, params: ChangeListParams) => ["changes", "list", { clusterId, ...params }] as const,
};

export const searchKeys = {
  query: (clusterId: string, q: string) => ["search", { clusterId, q }] as const,
};

export const planKeys = {
  all: ["plans"] as const,
  incident: (clusterId: string, incidentId: string) => ["plans", "incident", { clusterId, incidentId }] as const,
};

/** AI 应用页：window 是顶栏的时间范围（预设或自定义），取数时才换成 from / to */
export const genaiKeys = {
  all: ["genai"] as const,
  uses: (clusterId: string, window: string) => ["genai", "uses", { clusterId, window }] as const,
  calls: (clusterId: string, window: string, service: string, use: string) => ["genai", "calls", { clusterId, window, service, use }] as const,
  call: (clusterId: string, traceId: string, spanId: string, service: string) => ["genai", "call", { clusterId, traceId, spanId, service }] as const,
  content: (clusterId: string, traceId: string, spanId: string, service: string) => ["genai", "content", { clusterId, traceId, spanId, service }] as const,
};

/** 服务的运行时页签（window 同 genaiKeys） */
export const runtimeKeys = {
  service: (clusterId: string, namespace: string, service: string, window: string) => ["runtime", { clusterId, namespace, service, window }] as const,
};
