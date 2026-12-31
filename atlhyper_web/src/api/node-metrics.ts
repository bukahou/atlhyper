/**
 * 节点硬件指标 API
 *
 * 类型对齐 model_v3/metrics/node_metrics.go
 */

import { get } from "./request";
import type { Point, StoredHistory } from "@/types/node-metrics";
import type { components } from "@/types/api.gen";
import { withFields } from "@/lib/unreadable";

// ============================================================================
// API 响应类型
// ============================================================================

/** 节点与机器的历史，同一个样子 */
export interface HardwareHistory {
  series: Record<string, Point[]>;
  /** 这一段里网卡断开过的时刻（网络曲线上的标记），按时间先后 */
  nicDrops: NicDropMark[];
  /** 起点早于 8 天、由主控存着的给时才有；现查的为 null */
  stored: StoredHistory | null;
}

export interface NicDropMark {
  at: string;
  nic: string;
  times: number;
}

/** 看哪一段：最近几小时，或从什么时候到什么时候（RFC 3339，最多 8 天） */
export type ChartSpan = { hours: number } | { start: string; end: string };

/** 历史接口另外收得了的：最近多少天（最长 365），由主控存着的给 */
export type HistorySpan = ChartSpan | { days: number };

/** 最近多少天在取数那一刻换成起止，两头都给：只给起点的话，路上差几毫秒就超过一年，会被拒 */
export function historySpanParams(span: HistorySpan, now: number = Date.now()): ChartSpan {
  return "days" in span ? { start: new Date(now - span.days * 86400_000).toISOString(), end: new Date(now).toISOString() } : span;
}

type HistoryBody = components["schemas"]["NMNodeMetricsHistoryResponse"];

export function hardwareHistoryOf(body: HistoryBody): HardwareHistory {
  const { data, nicDrops, source, start, end, stepSeconds, dataFrom, mounts, disks } = withFields(body, "data");
  const stored = source === "stored" && stepSeconds !== undefined ? { start, end, stepSeconds, dataFrom, data: data ?? {}, mounts: mounts ?? [], disks: disks ?? [] } : null;
  return { series: data ?? {}, nicDrops: nicDrops ?? [], stored };
}

/** GET /api/v2/node-metrics/{name}/history */
export async function getNodeMetricsHistory(clusterId: string, nodeName: string, span: HistorySpan, signal?: AbortSignal): Promise<HardwareHistory> {
  const { data } = await get<HistoryBody>(`/api/v2/node-metrics/${encodeURIComponent(nodeName)}/history`, { cluster_id: clusterId, ...historySpanParams(span) }, signal);
  return hardwareHistoryOf(data);
}
