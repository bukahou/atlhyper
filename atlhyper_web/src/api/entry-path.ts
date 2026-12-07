/**
 * 入口路径 API（设置 → 集群，需要 clusters.manage）
 *
 * 一个集群从外面进来的流量经过哪些组件：网关这一段由后端从路由与网关对象推，网关之前的在这里声明。
 */

import type { components } from "@/types/api.gen";
import { del, get, post } from "./request";

/** 设置页这一节的全部数据：自动推的一段、声明的清单、可选的工作负载、可选项与上限 */
export type EntryPathView = components["schemas"]["EntryPathView"];
/** 声明的一项 */
export type EntryComponent = components["schemas"]["EntryComponent"];
/** 声明一项的请求体 */
export type EntryComponentInput = components["schemas"]["EntryComponentInput"];
/** 自动推出来的一个网关 */
export type EntryGateway = components["schemas"]["EntryGateway"];
/** 一个工作负载 */
export type WorkloadRef = components["schemas"]["WorkloadRef"];

function entryPathPath(clusterId: string): string {
  return `/api/v2/admin/clusters/${encodeURIComponent(clusterId)}/entry-path`;
}

/**
 * 读一个集群的入口路径（集群没登记也没在上报 404）
 * GET /api/v2/admin/clusters/{clusterId}/entry-path
 */
export function getEntryPath(clusterId: string, signal?: AbortSignal) {
  return get<components["schemas"]["EntryPathResponse"]>(entryPathPath(clusterId), undefined, signal);
}

/**
 * 声明一项（不合格 400，带字段与原因代码）
 * POST /api/v2/admin/clusters/{clusterId}/entry-path/components
 */
export function declareEntryComponent(clusterId: string, input: EntryComponentInput) {
  return post<components["schemas"]["EntryComponentResponse"]>(`${entryPathPath(clusterId)}/components`, input);
}

/**
 * 删一项（没有这一项 404）
 * DELETE /api/v2/admin/clusters/{clusterId}/entry-path/components/{id}
 */
export function removeEntryComponent(clusterId: string, id: number) {
  return del<components["schemas"]["MessageResponse"]>(`${entryPathPath(clusterId)}/components/${id}`);
}
