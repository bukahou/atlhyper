/**
 * AI 应用（S5）：集群里调用大模型的服务（含 AtlHyper 自己）。数来自链路里按大模型约定记的段。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type GenAIUses = components["schemas"]["GenAIUses"];
export type GenAIUse = components["schemas"]["GenAIUse"];
export type GenAIUseItem = components["schemas"]["GenAIUseItem"];
export type GenAITools = components["schemas"]["GenAITools"];
export type GenAIToolItem = components["schemas"]["GenAIToolItem"];
export type GenAITokenSum = components["schemas"]["GenAITokenSum"];
export type GenAIReasonCode = components["schemas"]["GenAIReasonCode"];
export type GenAICallList = components["schemas"]["GenAICallList"];
export type GenAICallItem = components["schemas"]["GenAICallItem"];
export type GenAICall = components["schemas"]["GenAICall"];
export type GenAIStep = components["schemas"]["GenAIStep"];
export type GenAIContent = components["schemas"]["GenAIContent"];

/** 时间范围：不给时后端看最近 24 小时 */
export interface GenAIWindow {
  from?: string;
  to?: string;
}

/** 筛选：命名空间 + 服务（同名服务在不同命名空间是两个）、模型；空串 = 全部，不带 */
export interface GenAIFilter {
  namespace: string;
  service: string;
  model: string;
  /** 与 service 一起用：只看这个环境（空串 = 未标环境）；不给 = 全部环境 */
  env?: string;
}

const filterParams = (f: GenAIFilter) => ({
  ...(f.namespace ? { namespace: f.namespace } : {}),
  ...(f.service ? { service: f.service } : {}),
  ...(f.service && f.env !== undefined ? { env: f.env } : {}),
  ...(f.model ? { model: f.model } : {}),
});

/** tz：看的人的时区（只用来把「最近 7 天每天」按看的人的日历切） */
export async function getGenAIUses(clusterId: string, window: GenAIWindow, filter: GenAIFilter, tz: string, signal?: AbortSignal): Promise<GenAIUses> {
  const params = { cluster_id: clusterId, ...window, tz, ...filterParams(filter) };
  return (await get<GenAIUses>("/api/v2/genai/uses", params, signal)).data;
}

export interface GenAICallsParams extends GenAIWindow {
  namespace?: string;
  service?: string;
  env?: string;
  model?: string;
  use?: string;
  limit?: number;
}

/** 汇总的筛选换成「最近的调用」的参数（两边同一套条件） */
export function callsParamsOf(filter: GenAIFilter): Pick<GenAICallsParams, "namespace" | "service" | "env" | "model"> {
  return filterParams(filter);
}

export async function listGenAICalls(clusterId: string, params: GenAICallsParams, signal?: AbortSignal): Promise<GenAICallList> {
  return (await get<GenAICallList>("/api/v2/genai/calls", { cluster_id: clusterId, ...params }, signal)).data;
}

const callPath = (traceId: string, spanId: string) => `/api/v2/genai/calls/${encodeURIComponent(traceId)}/${encodeURIComponent(spanId)}`;

export async function getGenAICall(clusterId: string, traceId: string, spanId: string, service: string, signal?: AbortSignal): Promise<GenAICall> {
  return (await get<GenAICall>(callPath(traceId, spanId), { cluster_id: clusterId, service }, signal)).data;
}

/** 提示词和回答（要 genai.content.read；每次查看都记审计） */
export async function getGenAICallContent(clusterId: string, traceId: string, spanId: string, service: string, signal?: AbortSignal): Promise<GenAIContent> {
  return (await get<GenAIContent>(`${callPath(traceId, spanId)}/content`, { cluster_id: clusterId, service }, signal)).data;
}
