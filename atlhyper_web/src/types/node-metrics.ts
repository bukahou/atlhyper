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

/** 主控存着的历史的一格：value 是平均，另有最低、最高、不满一天时有几个小时有数 */
export type StoredPoint = Schemas["NMTimeSeriesPoint"];

/** 起点早于 8 天的一段（source 为 stored）：按小时或按天一格，每个分区、每块盘各给各的 */
export interface StoredHistory {
  /** 按格取整之后的那一段 */
  start: string;
  end: string;
  stepSeconds: number;
  /** 从哪一刻起才存着；一格都还没有时没有 */
  dataFrom?: string;
  data: Record<string, StoredPoint[]>;
  mounts: NonNullable<Schemas["NMNodeMetricsHistoryResponse"]["mounts"]>;
  disks: NonNullable<Schemas["NMNodeMetricsHistoryResponse"]["disks"]>;
}
