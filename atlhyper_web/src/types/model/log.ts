/**
 * Log 数据模型 — 对齐 model/log/log.go
 *
 * 数据源: ClickHouse otel_logs 表
 * JSON tag 统一 camelCase，前端直接使用后端字段名。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

// ============================================================
// LogEntry — otel_logs 行的领域模型
// ============================================================

export type LogEntry = Schemas["LogEntry"];

// ============================================================
// Facets — 分面统计
// ============================================================

export type LogFacets = Schemas["LogFacets"];

// ============================================================
// Histogram — 直方图数据（服务端预聚合）
// ============================================================

/** 按级别分组的条数（ERROR / SEVERE / FATAL / CRITICAL → error，WARN / WARNING → warn，INFO → info，其余 → other；后端归组） */
export type LogLevelCounts = Schemas["LogLevelCounts"];

export type LogHistogramResult = Schemas["LogHistogramResult"];

// ============================================================
// QueryResult — 日志搜索结果
// ============================================================

export type LogQueryResult = Schemas["LogQueryResult"];
