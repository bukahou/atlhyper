/**
 * 集群底层（节点之间、磁盘写入、etcd、集群 DNS）
 */

import { get } from "./request";
import type { ObserveResponse } from "./observe-common";
import type { PlatformHealth } from "@/types/platform";

/** 集群底层正不正常：固定四行，判断在后端完成 */
export function getPlatformHealth(clusterId: string, signal?: AbortSignal) {
  return get<ObserveResponse<PlatformHealth>>("/api/v2/observe/platform", { cluster_id: clusterId }, signal);
}
