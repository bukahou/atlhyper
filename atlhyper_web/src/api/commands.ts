/**
 * Commands API
 *
 * 命令历史查询接口
 */

import { get } from "./request";
import type { components } from "@/types/api.gen";

/** 写操作（重启 / 扩缩容 / 改镜像 / 封锁节点）下发后的响应：指令已入队，由 Agent 稍后执行 */
export type CommandResponse = components["schemas"]["OpsCommandAccepted"];

/** 写操作的请求体（类型由规格生成） */
export type OpsTargetRequest = components["schemas"]["OpsTargetRequest"];
export type OpsNodeRequest = components["schemas"]["OpsNodeRequest"];
export type OpsScaleRequest = components["schemas"]["OpsScaleRequest"];
export type OpsImageRequest = components["schemas"]["OpsImageRequest"];

/** 指令状态（GET /api/v2/commands/{id}；结果只带成败与原因，不带输出） */
export interface CommandStatus {
  commandId: string;
  /** 指令所属的集群 */
  clusterId?: string;
  /** unknown = 结果未知：指令已交给 Agent（或主控重启前没确认有没有交出），执行结果没记下来，可能已经执行 */
  status: components["schemas"]["CmdStatus"]["status"];
  /** code = 失败类别（not_configured / invalid_params / timeout / unavailable / rejected / forbidden / not_found / failed）；页面按它说原因，不显示 error 原文 */
  result?: { success: boolean; error?: string; code?: string; execTime?: number };
  createdAt?: string;
  startedAt?: string;
  finishedAt?: string;
}

/** 查询一条指令的当前状态 */
export function getCommandStatus(commandId: string, signal?: AbortSignal) {
  return get<CommandStatus>(`/api/v2/commands/${encodeURIComponent(commandId)}`, undefined, signal);
}

// 命令历史记录
export interface CommandHistory {
  id: number;
  commandId: string;
  clusterId: string;
  source: string; // web / ai
  userId: number;
  action: string; // restart / scale / delete_pod / cordon / uncordon
  targetKind: string;
  targetNamespace: string;
  targetName: string;
  params: string; // JSON
  status: string; // pending / running / success / failed / timeout / unknown
  result: string; // JSON
  errorMessage: string;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
  durationMs: number;
}

// 查询参数
export interface CommandQueryParams {
  clusterId?: string;
  source?: string;
  status?: string;
  action?: string;
  search?: string;
  limit?: number;
  offset?: number;
}

// 响应格式
export interface CommandListResponse {
  commands: CommandHistory[];
  total: number;
}
