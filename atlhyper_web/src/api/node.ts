/**
 * Node API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换（含 CPU/内存单位转换），前端直接使用
 */

import type { CommandResponse, OpsNodeRequest } from "./commands";
import { post } from "./request";

/**
 * 封锁 Node（需要 Operator 权限）
 * POST /api/v2/ops/nodes/cordon
 */
export function cordonNode(data: { ClusterID: string; Node: string }) {
  return post<CommandResponse>("/api/v2/ops/nodes/cordon", {
    clusterId: data.ClusterID,
    name: data.Node,
  } satisfies OpsNodeRequest);
}

/**
 * 解封 Node（需要 Operator 权限）
 * POST /api/v2/ops/nodes/uncordon
 */
export function uncordonNode(data: { ClusterID: string; Node: string }) {
  return post<CommandResponse>("/api/v2/ops/nodes/uncordon", {
    clusterId: data.ClusterID,
    name: data.Node,
  } satisfies OpsNodeRequest);
}
