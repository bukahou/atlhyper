// types/node-metrics.ts
// 节点指标类型：节点指标列表接口（listNodeMetrics）的类型由 api/openapi.yaml 生成（types/api.gen.ts），
// 这里只给生成的类型起常用的名字；规格以外的接口（趋势、汇总）仍在下方手写。

import type { components } from "./api.gen";

type Schemas = components["schemas"];

/** 节点指标列表的一项：上报的读数 + 后端派生值 + 后端判定的等级 */
export type NodeMetricsView = Schemas["NodeMetricsView"];

/** 单个节点：节点表那一行 + 硬件与系统 */
export type NodeDetail = Schemas["NodeDetailResponse"]["data"];
export type NodeSystemInfo = Schemas["NodeSystemInfo"];
export type NodeChartBaseline = Schemas["NodeChartBaseline"];

/** 基础设施页顶上四个数与「按命名空间」（内嵌原有的概要字段） */
export type InfraSummary = Schemas["InfraSummary"];

/** 上报的读数部分（不含后端派生值、等级，以及从 K8s 快照补的角色、Pod 数、曲线、状态） */
export type NodeMetrics = Omit<
  NodeMetricsView,
  "primaryDiskIndex" | "cpuLoadPerCore" | "fileFdUsagePct" | "conntrackUsagePct" | "levels" | "role" | "pods" | "series" | "status" | "nic"
>;

// ============================================================================
// 时序数据（趋势图用） — 对齐 Go Point
// ============================================================================
export interface Point {
  timestamp: string;   // ISO 8601
  value: number;
}

// ============================================================================
// 集群节点指标概览 — 对齐 Go Summary
// ============================================================================
export interface Summary {
  /** 有几台、几台在线；不知道时为 null（与 0 台分开） */
  totalNodes: number | null;
  onlineNodes: number | null;
  /** 平均与最高：一台节点都没有读数时为 null，⛔ 不显示成 0 */
  avgCpuPct: number | null;
  avgMemPct: number | null;
  maxCpuPct: number | null;
  maxMemPct: number | null;
  /** 没有节点报温度时为 null */
  maxCpuTemp: number | null;
}
