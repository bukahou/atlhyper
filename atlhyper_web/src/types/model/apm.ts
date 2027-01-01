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

export type Span = Schemas["APMSpan"];

// ============================================================
// TraceSummary — Trace 列表项
// ============================================================

export type TraceSummary = Schemas["APMTraceSummary"];

// ============================================================
// TraceDetail — 完整 Trace（瀑布图）
// ============================================================

export type TraceDetail = Schemas["APMTraceDetail"];

/** 一条链路画给人看的样子：每一步、时间花在哪、经过了谁（都是后端排好的） */
export type TraceFlow = components["schemas"]["APMTraceFlow"];
export type TraceStep = TraceFlow["steps"][number];

/** 链路详情页：加上失败与否、默认选中的一段（判法只在后端） */
export type TraceDetailView = Schemas["APMTraceDetailView"];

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
