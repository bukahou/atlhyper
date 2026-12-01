/**
 * ⌘K 搜索的查询：输入停顿后才查（由调用方防抖），切换搜索词时先留着上一次的结果
 */
import { keepPreviousData, queryOptions } from "@tanstack/react-query";
import { search } from "@/api/search";
import { searchKeys } from "./keys";

export function searchQuery(clusterId: string, q: string) {
  return queryOptions({
    queryKey: searchKeys.query(clusterId, q),
    queryFn: ({ signal }) => search(clusterId, q, signal),
    staleTime: 15_000,
    placeholderData: keepPreviousData,
    enabled: clusterId !== "" && q.length > 0 && q.length <= 64,
  });
}
