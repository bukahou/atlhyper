/**
 * ⌘K 搜索的查询：输入停顿后才查（由调用方防抖），切换搜索词时先留着上一次的结果
 */
import { keepPreviousData, queryOptions } from "@tanstack/react-query";
import { search } from "@/api/search";
import { searchKeys } from "./keys";

/** 搜索词上限（与后端 model.MaxSearchQuery 相同；超过时不发请求，面板写明） */
export const MAX_SEARCH_QUERY = 64;

export function searchQuery(clusterId: string, q: string) {
  const searchable = clusterId !== "" && q.length > 0 && q.length <= MAX_SEARCH_QUERY;
  return queryOptions({
    queryKey: searchKeys.query(clusterId, q),
    queryFn: ({ signal }) => search(clusterId, q, signal),
    staleTime: 15_000,
    // 停用的查询也会显示占位数据：不发请求时不留上一次的结果（否则「太长」旁边还列着上一个词搜到的）
    placeholderData: searchable ? keepPreviousData : undefined,
    enabled: searchable,
  });
}
