/**
 * 节点硬件指标 API
 *
 * 类型对齐 model_v3/metrics/node_metrics.go
 */

import { get } from "./request";
import type { NodeMetrics, Point, Summary } from "@/types/node-metrics";
import { withFields } from "@/lib/unreadable";

// ============================================================================
// API 响应类型
// ============================================================================

export interface ClusterNodeMetricsResult {
  summary: Summary;
  nodes: NodeMetrics[];
}

export interface NodeMetricsHistoryResult {
  nodeName: string;
  start: Date;
  end: Date;
  data: Record<string, Point[]>;
  /** 主磁盘的读写取不到的原因（后端按快照判）：lvm_volume = 系统盘是 LVM 等卷，root_device = 只写着 /dev/root、认不出是哪块；取得到为 null */
  diskIOUnavailable: "lvm_volume" | "root_device" | null;
  /** 这一段里网卡断开过的时刻（网络曲线上的标记），按时间先后 */
  nicDrops: NicDropMark[];
}

export interface NicDropMark {
  at: string;
  nic: string;
  times: number;
}

/**
 * 获取节点历史数据
 * @param clusterId 集群 ID
 * @param nodeName 节点名称
 * @param hours 时间范围（小时），默认 24
 */
export async function getNodeMetricsHistory(
  clusterId: string,
  nodeName: string,
  hours: number = 24,
  signal?: AbortSignal,
): Promise<NodeMetricsHistoryResult> {
  const response = await get<{ nodeName: string; start: string; end: string; data: Record<string, Point[]>; diskIOUnavailable?: "lvm_volume" | "root_device"; nicDrops: NicDropMark[] }>(
    `/api/v2/node-metrics/${encodeURIComponent(nodeName)}/history`,
    { cluster_id: clusterId, hours },
    signal,
  );

  const data = withFields(response.data, "data");
  return {
    nodeName: data.nodeName,
    start: new Date(data.start),
    end: new Date(data.end),
    data: data.data || {},
    diskIOUnavailable: data.diskIOUnavailable ?? null,
    nicDrops: data.nicDrops ?? [],
  };
}
