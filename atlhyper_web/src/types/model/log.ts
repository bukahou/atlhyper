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

type LogHistogramBucket = Schemas["LogHistogramBucket"];

/** 按级别分组的条数（ERROR / SEVERE / FATAL / CRITICAL → error，WARN / WARNING → warn，INFO → info，其余 → other；后端归组） */
export type LogLevelCounts = Schemas["LogLevelCounts"];

type LogHistogramPoint = Schemas["LogHistogramPoint"];

export interface LogHistogramResult {
  /** 两种来源各有几条；正按另一种筛着、说不出来时为 null */
  sources?: { app: number | null; container: number | null };
  buckets: LogHistogramBucket[];
  intervalMs: number;         // 桶间隔（毫秒）
  /** 每个桶一点、从早到晚（新版 Agent 才有） */
  points?: LogHistogramPoint[];
  /** 这个时间窗的总数与各级别条数（新版 Agent 才有） */
  total?: number;
  levels?: LogLevelCounts;
  /** 同一个时间窗、同样筛选条件下按（服务，环境）、按命名空间的条数（从多到少；旧版 Agent 没有） */
  /** 按（服务，环境）一行；同名的几行靠什么分开由后端给（distinguishBy） */
  services?: { service: string; environment: string; count: number; distinguishBy: "" | "environment" | "namespace" | "both" }[] | null;
  namespaces?: { namespace: string; count: number }[] | null;
  /** 按环境的条数（同一个时间窗、同样筛选条件；没报环境的是空串一项；旧版 Agent 没有）：两个以上时给环境筛选 */
  environments?: { environment: string; count: number }[] | null;
  /** 没算容器日志时给：同样的时间段与筛选下它们另有几条（不看关键词） */
  containerLogs?: number;
  /** 柱图取的哪段时间（后端给） */
  window?: { minutes: number; from: string; to: string };
}

// ============================================================
// QueryResult — 日志搜索结果
// ============================================================

export interface LogQueryResult {
  logs: LogEntry[];
  total: number;
  facets: LogFacets;
  /** 这一页取的哪段时间（后端把相对时间窗换成的绝对起止）；按链路查时为 null。暂停刷新、往前翻时原样传回 */
  window?: { from: string; to: string } | null;
  /** 下一页（更早的）的 offset；没有更早的、或已到 maxRows 时为 null */
  nextOffset?: number | null;
  /** 最多往前翻到第几条 */
  maxRows?: number;
  /** 没有看容器日志的权限时给：同样的时间段与筛选下另有几条容器日志没给（不看关键词） */
  containerLogs?: number;
}
