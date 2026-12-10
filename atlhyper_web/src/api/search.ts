/**
 * ⌘K 搜索（C7）：服务、Pod、节点、工作负载、入口域名、最近的事件。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type SearchResult = components["schemas"]["SearchResult"];
export type SearchHit = SearchResult["hits"][number];

export async function search(clusterId: string, q: string, signal?: AbortSignal): Promise<SearchResult> {
  return (await get<SearchResult>("/api/v2/search", { cluster_id: clusterId, q }, signal)).data;
}
