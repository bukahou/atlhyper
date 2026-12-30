/**
 * 查询键工厂
 *
 * 键的形状固定为 [域, 资源, 范围]。页面不手写键，一律用这里的工厂：
 * - clusterId 进键：切换集群即切换缓存，旧集群的数据不会显示在新集群下
 * - 演示数据不经过查询（页面直接取 mock/），所以键里不分真实与演示
 */
import type { CorrelationSubject, DurationSlice, LogHistogramParams, LogQueryParams, OperationSort, OperationSubject, TraceFilter } from "@/types/observe-query";
import type { TimeRangeParams } from "@/lib/time-range";
import type { ServiceSeriesScope } from "@/api/observe-apm";

export const sessionKeys = {
  clusterList: () => ["session", "cluster-list"] as const,
  /** 外部登录方式。登录前就要用，与当前主体无关 */
  authProviders: () => ["session", "auth-providers"] as const,
  /** 刚才没让进来的是哪个账号（只取得到一次） */
  refusedAccount: () => ["session", "refused-account"] as const,
  /** 登录与密码的规则，与当前主体无关 */
  accountRules: () => ["session", "account-rules"] as const,
};

// 其余域的键按域分文件，统一从这里导出：使用方只认 keys.ts 这一个入口
export * from "./keys-aiops";
export * from "./keys-management";
export * from "./keys-probes";
export * from "./keys-ui";

/**
 * 集群资源的种类。
 *
 * 同一个值既用来拼查询键，也用来决定改动后刷新哪一类清单。
 */
export type ClusterResourceKind =
  | "pod"
  | "node"
  | "deployment"
  | "service"
  | "namespace"
  | "ingress"
  | "statefulset"
  | "daemonset"
  | "job"
  | "cronjob"
  | "pv"
  | "pvc"
  | "netpol"
  | "quota"
  | "limit"
  | "sa"
  | "hpa"
  | "gateway"
  | "httproute";

/** 带 namespace 的资源里的某一个对象（详情弹窗指向的那一行） */
export interface NamespacedTarget {
  namespace: string;
  name: string;
}

/** 某个资源自己的事件时间线指向的对象；集群级资源没有 namespace */
export interface EventSubject {
  kind: string;
  namespace?: string;
  name: string;
}

/** 一路日志：哪个 Pod 的哪个容器、取最后多少行 */
export interface PodLogStream {
  namespace: string;
  podName: string;
  /** 空串 = 不指定容器，由后端取默认容器 */
  containerName: string;
  tailLines: number;
  /** 读上一次运行（被终止前）的日志 */
  previous: boolean;
}

/** 某类资源的全部列表查询（不分集群与数据源）。只用来按前缀失效 */
const resourceLists = (kind: ClusterResourceKind) => ["cluster", `${kind}-list`] as const;
/** 某类资源的全部详情查询（不分集群与数据源）。只用来按前缀失效 */
const resourceDetails = (kind: ClusterResourceKind) => ["cluster", `${kind}-detail`] as const;

export const clusterKeys = {
  events: (clusterId: string) => ["cluster", "events", { clusterId }] as const,

  resourceLists,
  resourceList: (kind: ClusterResourceKind, clusterId: string) =>
    ["cluster", `${kind}-list`, { clusterId }] as const,
  /** 平铺列表（新界面资源清单）：与带卡片统计的概览数据形状不同，键要分开；前缀相同，写操作后一起失效 */
  resourceFlatList: (kind: ClusterResourceKind, clusterId: string) =>
    ["cluster", `${kind}-list`, { clusterId, shape: "flat" }] as const,

  resourceDetails,
  /** 详情的键带 namespace 与 name：连续点不同行时，显示的一定是最后点的那一行 */
  resourceDetail: (
    kind: ClusterResourceKind,
    clusterId: string,
    target: { namespace?: string; name: string },
  ) => ["cluster", `${kind}-detail`, { clusterId, namespace: target.namespace ?? "", name: target.name }] as const,

  /** 写操作之后要重新取数的范围：该类资源的全部列表与详情 */
  resourceScope: (kind: ClusterResourceKind) => [resourceLists(kind), resourceDetails(kind)] as const,

  configMapList: (clusterId: string, namespace: string) =>
    ["cluster", "configmap-list", { clusterId, namespace }] as const,
  secretList: (clusterId: string, namespace: string) =>
    ["cluster", "secret-list", { clusterId, namespace }] as const,
  configMapData: (clusterId: string, target: NamespacedTarget) =>
    ["cluster", "configmap-data", { clusterId, namespace: target.namespace, name: target.name }] as const,
  secretData: (clusterId: string, target: NamespacedTarget) =>
    ["cluster", "secret-data", { clusterId, namespace: target.namespace, name: target.name }] as const,

  resourceEvents: (clusterId: string, subject: EventSubject) =>
    [
      "cluster",
      "resource-events",
      { clusterId, kind: subject.kind, namespace: subject.namespace ?? "", name: subject.name },
    ] as const,

  /** 行数进键：换行数就是另一份数据。stream 为 null 表示查看器关着，没有要取的日志 */
  podLogs: (clusterId: string, stream: PodLogStream | null) =>
    [
      "cluster",
      "pod-logs",
      {
        clusterId,
        namespace: stream?.namespace ?? "",
        name: stream?.podName ?? "",
        container: stream?.containerName ?? "",
        tailLines: stream?.tailLines ?? 0,
        previous: stream?.previous ?? false,
      },
    ] as const,
};

// ============================================================
// 观测信号（Metrics / Logs / APM / SLO）
//
// 每个信号一个域，`all` 是该域的前缀：页头的手动刷新与写操作后的失效按它匹配。
// 时间范围进键时用 TimeRangeParams —— 相对范围只有描述（"1h"），没有现算的时间戳，键才稳定。
// ============================================================

export const observeKeys = {
  /** 各信号的数据新鲜度。不分信号：四个观测页共用同一份 */
  signalFreshness: (clusterId: string) => ["observe", "signal-freshness", { clusterId }] as const,
};

export const metricsKeys = {
  all: ["metrics"] as const,
  snapshot: (clusterId: string) => ["metrics", "snapshot", { clusterId }] as const,
  hardware: (clusterId: string) => ["metrics", "hardware", { clusterId }] as const,
  platform: (clusterId: string) => ["metrics", "platform", { clusterId }] as const,
  /** 节点与小时数进键：每个「节点 + 时间范围」各自缓存 */
  nodeHistory: (clusterId: string, nodeName: string, hours: number) =>
    ["metrics", "node-history", { clusterId, nodeName, hours }] as const,
};

export const logsKeys = {
  all: ["logs"] as const,
  histogram: (clusterId: string, params: LogHistogramParams) =>
    ["logs", "histogram", { clusterId, ...params }] as const,
  /** 日志页的列表（按页往前翻） */
  pages: (clusterId: string, params: LogQueryParams) =>
    ["logs", "pages", { clusterId, ...params }] as const,
  summary: (clusterId: string) => ["logs", "summary", { clusterId }] as const,
  /** 某条链路关联的日志（链路详情里的「日志」标签页） */
  traceLogs: (clusterId: string, traceId: string, limit: number) =>
    ["logs", "trace-logs", { clusterId, traceId, limit }] as const,
};

/** 只要认得出是哪个接口的几项：清单那一行的数每次刷新都在变，不进键 */
const subjectOf = ({ service, namespace, environment, name }: OperationSubject) => ({ service, namespace, environment, name });

export const apmKeys = {
  all: ["apm"] as const,
  services: (clusterId: string, range: TimeRangeParams) =>
    ["apm", "services", { clusterId, ...range }] as const,
  topology: (clusterId: string, range: TimeRangeParams) =>
    ["apm", "topology", { clusterId, ...range }] as const,
  operations: (clusterId: string, envGroup: string | null, sort: OperationSort, range: TimeRangeParams) =>
    ["apm", "operations", { clusterId, envGroup, sort, ...range }] as const,
  operationLatency: (clusterId: string, operation: OperationSubject, range: TimeRangeParams) =>
    ["apm", "operation-latency", { clusterId, ...subjectOf(operation), ...range }] as const,
  operationRequests: (clusterId: string, operation: OperationSubject, slice: DurationSlice | null, range: TimeRangeParams) =>
    ["apm", "operation-requests", { clusterId, ...subjectOf(operation), ...slice, ...range }] as const,
  traces: (clusterId: string, filter: TraceFilter, range: TimeRangeParams) =>
    ["apm", "traces", { clusterId, ...filter, ...range }] as const,
  /** 某个操作的链路样本序列（链路详情里前后翻样本用） */
  operationSamples: (clusterId: string, filter: TraceFilter, range: TimeRangeParams) =>
    ["apm", "operation-samples", { clusterId, ...filter, ...range }] as const,
  /** traceId 进键：快速切换链路时，显示的一定是最后点的那条 */
  traceDetail: (clusterId: string, traceId: string) =>
    ["apm", "trace-detail", { clusterId, traceId }] as const,
  /** 命名空间与环境进键（env 为空串 = 未标环境，与不带是两份） */
  serviceSeries: (clusterId: string, serviceName: string, range: TimeRangeParams, scope: ServiceSeriesScope = {}) =>
    ["apm", "service-series", { clusterId, serviceName, ...range, ...scope }] as const,
  httpStats: (clusterId: string, serviceName: string, range: TimeRangeParams) =>
    ["apm", "http-stats", { clusterId, serviceName, ...range }] as const,
  dbStats: (clusterId: string, serviceName: string, range: TimeRangeParams) =>
    ["apm", "db-stats", { clusterId, serviceName, ...range }] as const,
  correlations: (clusterId: string, subject: CorrelationSubject, range: TimeRangeParams) =>
    [
      "apm",
      "correlations",
      {
        clusterId,
        serviceName: subject.serviceName,
        correlationMode: subject.correlationMode,
        operation: subject.operation ?? "",
        ...range,
      },
    ] as const,
};

export const environmentKeys = {
  all: ["environment"] as const,
  check: (clusterId: string) => ["environment", "check", { clusterId }] as const,
  brief: (clusterId: string) => ["environment", "brief", { clusterId }] as const,
  clusters: () => ["environment", "clusters"] as const,
};

export const sloKeys = {
  all: ["slo"] as const,
  /** window 是 SLO 的预聚合窗口（1h / 6h / 24h / 3d / 7d），不是任意时间范围 */
  domains: (clusterId: string, window: string) =>
    ["slo", "domains", { clusterId, window }] as const,
  /** 按顶栏的时间范围取（后端选窗口） */
  domainsForRange: (clusterId: string, range: TimeRangeParams) => ["slo", "domains-range", { clusterId, ...range }] as const,
  domainHistory: (clusterId: string, host: string, window: string) =>
    ["slo", "domain-history", { clusterId, host, window }] as const,
  latency: (clusterId: string, domain: string, window: string) =>
    ["slo", "latency", { clusterId, domain, window }] as const,
  errors: (clusterId: string, host: string, window: string) => ["slo", "domain-errors", { clusterId, host, window }] as const,
};
