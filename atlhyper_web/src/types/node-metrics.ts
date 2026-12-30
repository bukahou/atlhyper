// types/node-metrics.ts
// 节点指标类型：节点指标列表接口（listNodeMetrics）的类型由 api/openapi.yaml 生成（types/api.gen.ts），
// 这里只给生成的类型起常用的名字；规格以外的接口（趋势、汇总）仍在下方手写。

import type { components } from "./api.gen";

type Schemas = components["schemas"];

/** 节点指标列表的一项：上报的读数 + 后端派生值 + 后端判定的等级 */
export type NodeMetricsView = Schemas["NodeMetricsView"];

/** 单个节点：节点表那一行 + 硬件与系统 */
export type NodeDetail = Schemas["NodeDetailResponse"]["data"];export type NodeChartBaseline = Schemas["NodeChartBaseline"];

/** 基础设施页顶上四个数与「按命名空间」（内嵌原有的概要字段） */
export type InfraSummary = Schemas["InfraSummary"];

// ============================================================================
// 时序数据（趋势图用） — 对齐 Go Point
// ============================================================================
export interface Point {
  timestamp: string;   // ISO 8601
  value: number;
}
