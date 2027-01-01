/**
 * APM 数据模型 — 对齐 model/apm（trace.go / service.go / topology.go / series.go）
 *
 * 数据源: ClickHouse otel_traces 表
 * JSON tag 统一 camelCase，前端直接使用后端字段名。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

// ============================================================
// Span — otel_traces 行的领域模型
// ============================================================

type SpanHTTP = Schemas["APMSpanHTTP"];

/** 远程调用 */
type SpanRPC = Schemas["APMSpanRPC"];

/** 调用一侧的段调的是谁：被调的服务（链路里它下一段的服务）、被调方的地址 */
type SpanPeer = Schemas["APMSpanPeer"];

type SpanDB = Schemas["APMSpanDB"];

type SpanResource = Schemas["APMSpanResource"];

type SpanEvent = Schemas["APMSpanEvent"];

type SpanError = Schemas["APMSpanError"];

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

export type TraceSummary = Schemas["APMTraceSummary"];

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

/** 一条链路画给人看的样子：每一步、时间花在哪、经过了谁（都是后端排好的） */
export type TraceFlow = components["schemas"]["APMTraceFlow"];
export type TraceStep = TraceFlow["steps"][number];

/** 链路详情页：加上失败与否、默认选中的一段（判法只在后端） */
export interface TraceDetailView extends TraceDetail {
  hasError: boolean;
  focusSpanId: string;
  flow: TraceFlow;
}

// ============================================================
// Correlations — 相关性分析（对齐 model/apm/correlation.go）
// ============================================================

export type CorrelationMode = "latency" | "failure";
export type CorrelationResult = Schemas["APMCorrelationResult"];

// ============================================================
// APMTimePoint — 服务时序趋势数据点（Concentrator 预聚合）
// ============================================================

export interface APMTimePoint {
  timestamp: string;   // ISO 8601
  rps: number;
  // 没有请求的那一格不给成功率与延迟（只有起点早于 8 天的历史里会有这样的格子）
  successRate?: number; // 0-1
  avgMs?: number;
  p95Ms?: number;
  p99Ms?: number;
  errorCount: number;
}

export interface APMServiceSeriesResponse {
  service: string;
  namespace: string;
  points: APMTimePoint[];
}
