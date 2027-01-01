/**
 * Commands API
 *
 * 命令历史查询接口
 */

import { get } from "./request";
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

/** 写操作（重启 / 扩缩容 / 改镜像 / 封锁节点）下发后的响应：指令已入队，由 Agent 稍后执行 */
export type CommandResponse = components["schemas"]["OpsCommandAccepted"];

/** 写操作的请求体（类型由规格生成） */
export type OpsTargetRequest = components["schemas"]["OpsTargetRequest"];
export type OpsNodeRequest = components["schemas"]["OpsNodeRequest"];
export type OpsScaleRequest = components["schemas"]["OpsScaleRequest"];
export type OpsImageRequest = components["schemas"]["OpsImageRequest"];

/** 指令状态（GET /api/v2/commands/{id}；结果只带成败与原因，不带输出） */
export type CommandStatus = Schemas["CmdStatus"];

/** 查询一条指令的当前状态 */
export function getCommandStatus(commandId: string, signal?: AbortSignal) {
  return get<CommandStatus>(`/api/v2/commands/${encodeURIComponent(commandId)}`, undefined, signal);
}
