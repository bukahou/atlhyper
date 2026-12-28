/**
 * 外部程序（Claude 这类 MCP 客户端）的连接 API（要登录，只碰本人自己的）
 *
 * 类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

type Schemas = components["schemas"];

export type ConnectedProgram = Schemas["ConnectedProgram"];
export type OwnPrograms = Schemas["OwnProgramsResponse"]["data"];
export type ConnectPrompt = Schemas["ConnectPrompt"];
export type ConnectStep = Schemas["ConnectStepResponse"]["data"];
export type ConnectDecision = Schemas["ConnectDecision"];
export type MCPDataKind = Schemas["MCPDataKind"];

/**
 * 已连接的程序，与在程序里填的地址
 * GET /api/v2/auth/account/programs
 */
export function getOwnPrograms(signal?: AbortSignal) {
  return get<Schemas["OwnProgramsResponse"]>("/api/v2/auth/account/programs", undefined, signal);
}

/**
 * 断开一个（503 programs_kept = 可能没断干净，再断开一次）
 * POST /api/v2/auth/account/programs/disconnect
 */
export function disconnectOwnProgram(programId: string) {
  return post<Schemas["MessageResponse"]>("/api/v2/auth/account/programs/disconnect", { programId } satisfies Schemas["DisconnectProgramRequest"]);
}

/**
 * 断开全部
 * POST /api/v2/auth/account/programs/disconnect-all
 */
export function disconnectAllOwnPrograms() {
  return post<Schemas["MessageResponse"]>("/api/v2/auth/account/programs/disconnect-all", {});
}

/**
 * 允许页打开时：要问什么，或直接要去哪里
 * POST /api/v2/auth/connect/request
 */
export function continueConnection(request: string, signal?: AbortSignal) {
  return post<Schemas["ConnectStepResponse"]>("/api/v2/auth/connect/request", { request } satisfies Schemas["ConnectRequest"], signal);
}

/**
 * 点了允许
 * POST /api/v2/auth/connect/allow
 */
export function allowProgram(decision: ConnectDecision) {
  return post<Schemas["ConnectStepResponse"]>("/api/v2/auth/connect/allow", decision);
}

/**
 * 点了拒绝
 * POST /api/v2/auth/connect/deny
 */
export function denyProgram(decision: ConnectDecision) {
  return post<Schemas["ConnectStepResponse"]>("/api/v2/auth/connect/deny", decision);
}
