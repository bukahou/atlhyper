/**
 * 中间件页的取数：清单（详情也从它里面认出是哪一套）与一套的曲线
 */
import type { ChartSpan } from "@/api/node-metrics";
import { queryOptions } from "@tanstack/react-query";
import { getMiddleware, getMiddlewareHistory } from "@/api/middleware";
import { withFields } from "@/lib/unreadable";
import { middlewareKeys } from "./keys";
import { REFRESH } from "./refresh";

export function middlewareQuery(clusterId: string) {
  return queryOptions({
    queryKey: middlewareKeys.list(clusterId),
    queryFn: async ({ signal }) => withFields((await getMiddleware(clusterId, signal)).data, "state", "insight", "systems"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** measured：这一套有没有自己的数；没有时不去问 */
export function middlewareHistoryQuery(clusterId: string, id: string, span: ChartSpan, measured: boolean) {
  return queryOptions({
    queryKey: middlewareKeys.history(clusterId, id, span),
    queryFn: async ({ signal }) => withFields((await getMiddlewareHistory(clusterId, id, span, signal)).data, "curves").curves,
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && id !== "" && measured,
  });
}
