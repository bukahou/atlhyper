/**
 * 新界面新增接口的查询键（基础设施、结论句、资源个数、变更时间线）
 */
import type { ChangeListParams } from "@/api/changes";
import type { OpsPreviewTarget } from "@/api/ops-preview";
import type { InsightScope } from "@/api/insight";
import type { ErrorListFilter } from "@/api/errors";
import type { TimeRangeParams } from "@/lib/time-range";

export const infraKeys = {
  all: ["infra"] as const,
  summary: (clusterId: string) => ["infra", "summary", { clusterId }] as const,
  machines: (clusterId: string) => ["infra", "machines", { clusterId }] as const,
  counts: (clusterId: string) => ["infra", "resource-counts", { clusterId }] as const,
  node: (clusterId: string, nodeName: string) => ["infra", "node", { clusterId, nodeName }] as const,
  nodePrograms: (clusterId: string, nodeName: string, span: object) => ["infra", "node-programs", { clusterId, nodeName, ...span }] as const,
  nodePods: (clusterId: string, nodeName: string, sort: string) => ["infra", "node-pods", { clusterId, nodeName, sort }] as const,
};

/** 总览上的应用与机器 */
export const overviewKeys = {
  all: ["overview"] as const,
  apps: (clusterId: string) => ["overview", "apps", { clusterId }] as const,
  machines: (clusterId: string) => ["overview", "machines", { clusterId }] as const,
};

/** 不在 K8s 里的机器 */
export const machineKeys = {
  all: ["machines"] as const,
  list: (clusterId: string) => ["machines", "list", { clusterId }] as const,
  detail: (id: string) => ["machines", "detail", id] as const,
  programs: (id: string, span: object) => ["machines", "programs", { id, ...span }] as const,
  history: (id: string, span: object) => ["machines", "history", { id, ...span }] as const,
  logs: (id: string, filter: object) => ["machines", "logs", { id, filter }] as const,
  errorLogs: (id: string) => ["machines", "errorLogs", id] as const,
};

export const middlewareKeys = {
  all: ["middleware"] as const,
  list: (clusterId: string) => ["middleware", "list", { clusterId }] as const,
  history: (clusterId: string, id: string, span: object) => ["middleware", "history", { clusterId, id, ...span }] as const,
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
  history: (clusterId: string, name: string, span: object, scope: object) => ["services", "history", { clusterId, name, ...span, ...scope }] as const,
  releases: (clusterId: string, namespace: string, name: string) => ["services", "releases", { clusterId, namespace, name }] as const,
  map: (clusterId: string) => ["services", "map", { clusterId }] as const,
  directory: (clusterId: string) => ["services", "directory", { clusterId }] as const,
};

export const profileKeys = {
  targets: (clusterId: string, namespace: string, service: string, env?: string) => ["profiles", "targets", { clusterId, namespace, service, ...(env !== undefined ? { env } : {}) }] as const,
  // 抓完重取列表时不带 env：按前缀与部分键匹配，各环境的列表都重取
  list: (clusterId: string, namespace: string, service: string, env?: string) => ["profiles", "list", { clusterId, namespace, service, ...(env !== undefined ? { env } : {}) }] as const,
  detail: (id: string) => ["profiles", "detail", id] as const,
};

export const opsKeys = {
  preview: (clusterId: string, target: OpsPreviewTarget) => ["ops", "preview", { clusterId, ...target }] as const,
};

export const changeKeys = {
  all: ["changes"] as const,
  list: (clusterId: string, params: ChangeListParams) => ["changes", "list", { clusterId, ...params }] as const,
  pages: (clusterId: string, params: ChangeListParams) => ["changes", "pages", { clusterId, ...params }] as const,
};

export const searchKeys = {
  query: (clusterId: string, q: string) => ["search", { clusterId, q }] as const,
};

export const capacityKeys = {
  all: ["capacity"] as const,
  forecasts: (clusterId: string) => ["capacity", "forecasts", { clusterId }] as const,
  forecast: (clusterId: string, key: string) => ["capacity", "forecast", { clusterId, key }] as const,
  rightsizing: (clusterId: string) => ["capacity", "rightsizing", { clusterId }] as const,
};

export const planKeys = {
  all: ["plans"] as const,
  incident: (clusterId: string, incidentId: string) => ["plans", "incident", { clusterId, incidentId }] as const,
  unverified: (clusterId: string) => ["plans", "unverified", { clusterId }] as const,
};

export const errorKeys = {
  all: ["errors"] as const,
  cluster: (clusterId: string) => ["errors", { clusterId }] as const,
  list: (clusterId: string, range: TimeRangeParams, filter: ErrorListFilter) => ["errors", { clusterId }, "list", { ...range, ...filter }] as const,
  detail: (clusterId: string, fingerprint: string, range: TimeRangeParams) => ["errors", { clusterId }, "detail", { fingerprint, ...range }] as const,
};

/** AI 应用页：window 是顶栏的时间范围（预设或自定义），取数时才换成 from / to */
export const genaiKeys = {
  all: ["genai"] as const,
  uses: (clusterId: string, window: string, filter: { namespace: string; service: string; model: string }, tz = "") =>
    ["genai", "uses", { clusterId, window, ...filter, tz }] as const,
  calls: (clusterId: string, window: string, filter: { namespace: string; service: string; model: string }, use: string) =>
    ["genai", "calls", { clusterId, window, ...filter, use }] as const,
  call: (clusterId: string, traceId: string, spanId: string, service: string) => ["genai", "call", { clusterId, traceId, spanId, service }] as const,
  content: (clusterId: string, traceId: string, spanId: string, service: string) => ["genai", "content", { clusterId, traceId, spanId, service }] as const,
};

/** 服务的运行时页签（window 同 genaiKeys；env 不给 = 全部环境，空串 = 未标环境） */
export const runtimeKeys = {
  service: (clusterId: string, namespace: string, service: string, window: string, env?: string) =>
    ["runtime", { clusterId, namespace, service, window, env: env ?? null }] as const,
};

/** Pod 的资源曲线（kubelet 统计）：一个 Pod、一个工作负载的所有 Pod */
export const podSeriesKeys = {
  pod: (clusterId: string, namespace: string, name: string, metric: string, range: string) => ["pod-series", "pod", { clusterId, namespace, name, metric, range }] as const,
  workload: (clusterId: string, namespace: string, kind: string, name: string, metric: string, range: string) =>
    ["pod-series", "workload", { clusterId, namespace, kind, name, metric, range }] as const,
};

/** 接入体检：一个服务的（env 不给 = 后端定，空串 = 未标环境）与全部服务的一览 */
export const conformanceKeys = {
  service: (clusterId: string, namespace: string, name: string, env?: string) => ["conformance", "service", { clusterId, namespace, name, env: env ?? null }] as const,
  list: (clusterId: string) => ["conformance", "list", { clusterId }] as const,
};
