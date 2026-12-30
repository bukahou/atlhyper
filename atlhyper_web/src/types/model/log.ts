/**
 * Log 数据模型 — 对齐 model_v3/log/log.go
 *
 * 数据源: ClickHouse otel_logs 表
 * JSON tag 统一 camelCase，前端直接使用后端字段名。
 */

// ============================================================
// LogEntry — otel_logs 行的领域模型
// ============================================================

export interface LogEntry {
  timestamp: string;              // ISO 8601
  traceId: string;                // 关联 trace（空字符串=无关联）
  spanId: string;
  severity: string;               // "INFO" | "DEBUG" | "WARN" | "ERROR"
  severityNum: number;            // 9=INFO, 5=DEBUG, 13=WARN, 17=ERROR
  level: "error" | "warn" | "info" | "other"; // 级别类别（后端按类别表归好），配色与级别名按它
  serviceName: string;
  body: string;                   // 日志正文
  scopeName: string;              // 日志来源类全名
  attributes: Record<string, string>;
  resource: Record<string, string>;
  /** 说的是哪次请求（后端从字段认的）；字段里没有的不带 */
  request?: { method: string; path: string; status: number | null; failed: boolean; durationMs: number | null };
}

// ============================================================
// Facets — 分面统计
// ============================================================

interface LogFacet {
  value: string;
  count: number;
}

export interface LogFacets {
  services: LogFacet[];
  severities: LogFacet[];
  scopes: LogFacet[];
}

// ============================================================
// Histogram — 直方图数据（服务端预聚合）
// ============================================================

interface LogHistogramBucket {
  timestamp: string;          // ISO 8601
  severity: string;           // "INFO" | "DEBUG" | "WARN" | "ERROR"
  count: number;              // 该桶内的日志计数
}

/** 按级别分组的条数（ERROR / SEVERE / FATAL / CRITICAL → error，WARN / WARNING → warn，INFO → info，其余 → other；后端归组） */
export interface LogLevelCounts {
  error: number;
  warn: number;
  info: number;
  other: number;
}

interface LogHistogramPoint extends LogLevelCounts {
  timestamp: string;
}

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
