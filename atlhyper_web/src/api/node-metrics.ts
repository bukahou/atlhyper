/**
 * 节点硬件指标 API
 *
 * 类型对齐 model_v3/metrics/node_metrics.go
 */

import { get } from "./request";
import type { Point } from "@/types/node-metrics";
import { withFields } from "@/lib/unreadable";

// ============================================================================
// API 响应类型
// ============================================================================

export interface NodeMetricsHistoryResult {
  nodeName: string;
  start: Date;
  end: Date;
  data: Record<string, Point[]>;
  /** 这一段里网卡断开过的时刻（网络曲线上的标记），按时间先后 */
  nicDrops: NicDropMark[];
}

export interface NicDropMark {
  at: string;
  nic: string;
  times: number;
}

/** 看哪一段：最近几小时，或从什么时候到什么时候（RFC 3339，最多 8 天） */
export type ChartSpan = { hours: number } | { start: string; end: string };

/** GET /api/v2/node-metrics/{name}/history */
export async function getNodeMetricsHistory(
  clusterId: string,
  nodeName: string,
  span: ChartSpan,
  signal?: AbortSignal,
): Promise<NodeMetricsHistoryResult> {
  const response = await get<{ nodeName: string; start: string; end: string; data: Record<string, Point[]>; nicDrops: NicDropMark[] }>(
    `/api/v2/node-metrics/${encodeURIComponent(nodeName)}/history`,
    { cluster_id: clusterId, ...span },
    signal,
  );

  const data = withFields(response.data, "data");
  return {
    nodeName: data.nodeName,
    start: new Date(data.start),
    end: new Date(data.end),
    data: data.data || {},
    nicDrops: data.nicDrops ?? [],
  };
}
