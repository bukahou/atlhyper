/**
 * APM 数据模型 — 对齐 model_v3/apm（trace.go / service.go / topology.go / series.go）
 *
 * 数据源: ClickHouse otel_traces 表
 * JSON tag 统一 camelCase，前端直接使用后端字段名。
 */
import type { components } from "@/types/api.gen";

// ============================================================
// Span — otel_traces 行的领域模型
// ============================================================

interface SpanHTTP {
  method: string;
  route?: string;
  /** 完整地址（调用一侧才有） */
  url?: string;
  /** 路径，不带查询串 */
  path?: string;
  statusCode?: number;
  server?: string;
  serverPort?: number;
}

/** 远程调用 */
interface SpanRPC {
  system: string;
  service?: string;
  method?: string;
}

/** 调用一侧的段调的是谁：被调的服务（链路里它下一段的服务）、被调方的地址 */
interface SpanPeer {
  service?: string;
  address?: string;
}

interface SpanDB {
  system: string;
  name?: string;
  operation?: string;
  table?: string;
  statement?: string;
}

interface SpanResource {
  serviceVersion?: string;
  instanceId?: string;
  podName?: string;
  nodeName?: string;
  deploymentName?: string;
  namespaceName?: string;
  clusterName?: string;
  machineName?: string;
}

interface SpanEvent {
  timestamp: string; // ISO 8601
  name: string;
  attributes?: Record<string, string>;
}

type SpanErrorSource = "span_event" | "log_record" | "status_message" | "trace_log";

interface SpanError {
  type: string;
  message: string;
  stacktrace?: string;
  /** 证据来源：span 自带事件 / 同一段的日志记录 / 只有状态 / 同 trace 其他日志（旁证） */
  source?: SpanErrorSource;
  /** source=trace_log 时证据日志所属服务（可能是上游，不同于 span 自身） */
  sourceService?: string;
}

export interface Span {
  timestamp: string;      // ISO 8601
  traceId: string;
  spanId: string;
  parentSpanId: string;
  spanName: string;
  spanKind: string;       // "Server" | "Client" | "Internal" ... 见 @/lib/otel
  serviceName: string;
  duration: number;       // nanoseconds
  durationMs: number;     // milliseconds
  statusCode: string;     // "Unset" | "Ok" | "Error" 见 @/lib/otel
  statusMessage: string;
  /** 操作名（与接口统计、错误分组同一条规则，后端给）；调用别人的段为「方法 + 被调的路径」 */
  operation?: string;

  http?: SpanHTTP;
  db?: SpanDB;
  rpc?: SpanRPC;
  peer?: SpanPeer;
  resource: SpanResource;
  events: SpanEvent[];
  error?: SpanError;
  /** 瀑布图用（新版 Agent 才有，spans 已按瀑布图顺序排）：第几层、从整条链路开始过了多少毫秒 */
  depth?: number;
  offsetMs?: number;
}

// ============================================================
// TraceSummary — Trace 列表项
// ============================================================

export interface TraceSummary {
  traceId: string;
  rootService: string;
  rootOperation: string;
  services: string[];
  durationMs: number;
  spanCount: number;
  serviceCount: number;
  hasError: boolean;
  /** 出的错全是调用方的问题（4xx、AI 调工具被退回重来的） */
  errorClass?: "client";
  /** 经过的服务里有一个比它平时最慢的时候还慢（只在没选服务的列表里判） */
  slowerThanUsual: boolean;
  errorType?: string;
  errorMessage?: string;
  timestamp: string; // ISO 8601
}

/** 瀑布图里连着重复的几段（后端找好） */
export type SpanRun = components["schemas"]["APMTraceDetailView"]["repeats"][number];

// ============================================================
// TraceDetail — 完整 Trace（瀑布图）
// ============================================================

export interface TraceDetail {
  traceId: string;
  durationMs: number;
  serviceCount: number;
  spanCount: number;
  spans: Span[];
}

/** 链路详情页：加上失败与否、默认选中的一段（判法只在后端） */
export interface TraceDetailView extends TraceDetail {
  /** 连着重复的同一种操作：页面合成一行 */
  repeats: SpanRun[];
  hasError: boolean;
  focusSpanId: string;
  /** 自己花的时间最多的那一段；没有为空串，旧版主控不给 */
  slowestSpanId?: string;
  /** 最费时的一条路：从入口到自己花时间最多的那一段；旧版主控不给 */
  slowPath?: components["schemas"]["APMTraceDetailView"]["slowPath"];
}

// ============================================================
// Correlations — 相关性分析（对齐 model_v3/apm/correlation.go）
// ============================================================

export type CorrelationMode = "latency" | "failure";
type CorrelationImpact = "high" | "medium" | "low";

interface CorrelationItem {
  field: string;
  value: string;          // "(none)" = 字段缺失
  fgCount: number;
  bgCount: number;
  fgRatio: number;        // 0-1
  bgRatio: number;        // 0-1
  lift: number;
  score: number;
  impact: CorrelationImpact;
}

export interface CorrelationResult {
  mode: CorrelationMode;
  foregroundCount: number;
  backgroundCount: number;
  lowSample: boolean;     // 前景样本 < 5，仅供参考
  thresholdMs?: number;   // latency 模式的 P95 阈值
  items: CorrelationItem[];
}

// ============================================================
// APMTimePoint — 服务时序趋势数据点（Concentrator 预聚合）
// ============================================================

export interface APMTimePoint {
  timestamp: string;   // ISO 8601
  rps: number;
  successRate: number; // 0-1
  avgMs: number;
  p95Ms: number;
  p99Ms: number;
  errorCount: number;
}

export interface APMServiceSeriesResponse {
  service: string;
  namespace: string;
  points: APMTimePoint[];
}
