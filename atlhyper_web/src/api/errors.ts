/**
 * 错误合并（S4）：同一种错误（服务 + 错误类型 + 出错的操作）合成一条。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import type { TimeRangeParams } from "@/lib/time-range";
import { get, post } from "./request";

export type ErrorGroupList = components["schemas"]["ErrorGroupList"];
export type ErrorGroupItem = components["schemas"]["ErrorGroupItem"];
export type ErrorGroupState = components["schemas"]["ErrorGroupState"];
export type ErrorGroupClass = components["schemas"]["ErrorGroupClass"];
export type ErrorGroupDetail = components["schemas"]["ErrorGroupDetail"];
export type ErrorStackFrame = components["schemas"]["ErrorStackFrame"];
export type ErrorDimension = components["schemas"]["ErrorDimension"];

export interface ErrorListFilter {
  service?: string;
  /** 与 service 一起用：只要这个服务命名空间里的（空串 = 没有命名空间的）；不给 = 不分命名空间 */
  namespace?: string;
  state?: ErrorGroupState;
  /** 只要这一类：服务端的 / 调用方的问题 */
  class?: ErrorGroupClass;
  /** 只要这个环境的（空串 = 未标环境）；不给 = 全部环境 */
  env?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
}

/** 顶栏的时间范围 → 接口参数：预设传 since，自定义传 from / to */
export function windowParams(range: TimeRangeParams): Record<string, string> {
  if (range.startTime && range.endTime) return { from: range.startTime, to: range.endTime };
  return range.since ? { since: range.since } : {};
}

export async function listErrorGroups(clusterId: string, range: TimeRangeParams, filter: ErrorListFilter, signal?: AbortSignal): Promise<ErrorGroupList> {
  const params = { cluster_id: clusterId, ...windowParams(range), ...(filter.service ? { service: filter.service } : {}), ...(filter.service && filter.namespace !== undefined ? { namespace: filter.namespace } : {}), ...(filter.state ? { state: filter.state } : {}), ...(filter.class ? { class: filter.class } : {}), ...(filter.env !== undefined ? { env: filter.env } : {}), ...(filter.envGroup ? { env_group: filter.envGroup } : {}) };
  return (await get<ErrorGroupList>("/api/v2/errors", params, signal)).data;
}

export async function getErrorGroup(clusterId: string, fingerprint: string, range: TimeRangeParams, signal?: AbortSignal): Promise<ErrorGroupDetail> {
  return (await get<ErrorGroupDetail>(`/api/v2/errors/${encodeURIComponent(fingerprint)}`, { cluster_id: clusterId, ...windowParams(range) }, signal)).data;
}

export async function markErrorGroupKnown(clusterId: string, fingerprint: string): Promise<void> {
  await post(`/api/v2/errors/${encodeURIComponent(fingerprint)}/known?cluster_id=${encodeURIComponent(clusterId)}`);
}
