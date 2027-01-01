// types/observe.ts
// 观测模块的类型：数据新鲜度、链路、日志（由 api/openapi.yaml 生成）
import type { components } from "./api.gen";

type Schemas = components["schemas"];

/** 各信号的数据新鲜度。判定在后端完成，前端只渲染文案和颜色 */
export type FreshnessResponse = components["schemas"]["FreshnessResponse"];
export type TelemetryIntake = components["schemas"]["TelemetryIntake"];
/** 指标 / 链路 / 日志 / SLO / K8s */
export type FreshnessSignal = FreshnessResponse["signals"][number]["signal"];

// ── 链路 ──

export type Span = Schemas["APMSpan"];
/** 链路列表的一行 */
export type TraceSummary = Schemas["APMTraceSummary"];
/** 一条链路画给人看的样子：每一步、时间花在哪、经过了谁（都是后端排好的） */
export type TraceFlow = Schemas["APMTraceFlow"];
export type TraceStep = TraceFlow["steps"][number];
/** 链路详情页：加上失败与否、默认选中的一段（判法只在后端） */
export type TraceDetailView = Schemas["APMTraceDetailView"];
export type CorrelationMode = "latency" | "failure";
export type CorrelationResult = Schemas["APMCorrelationResult"];
/** 服务时序趋势数据点（Concentrator 预聚合） */
export type APMTimePoint = Schemas["APMTimePoint"];

// ── 日志 ──

export type LogEntry = Schemas["LogEntry"];
/** 按级别分组的条数（ERROR / SEVERE / FATAL / CRITICAL → error，WARN / WARNING → warn，INFO → info，其余 → other；后端归组） */
export type LogLevelCounts = Schemas["LogLevelCounts"];
export type LogHistogramResult = Schemas["LogHistogramResult"];
export type LogQueryResult = Schemas["LogQueryResult"];
