/**
 * AI 应用页的取数。时间范围跟顶栏（WindowRange：缓存键用范围本身，取数时才换成 from / to）。
 */
import { queryOptions } from "@tanstack/react-query";
import { callsParamsOf, getGenAICall, getGenAICallContent, getGenAIUses, listGenAICalls, type GenAIFilter } from "@/api/genai";
import { REFRESH } from "./refresh";
import { genaiKeys } from "./keys";
import type { WindowRange } from "./window-range";
import { withFields } from "@/lib/unreadable";

/** tz 是看的人的设备时区（后端只用它把「最近 7 天每天」按看的人的日历切） */
export function genaiUsesQuery(clusterId: string, range: WindowRange, filter: GenAIFilter, tz: string) {
  return queryOptions({
    queryKey: genaiKeys.uses(clusterId, range.key, filter, tz),
    queryFn: async ({ signal }) => withFields(await getGenAIUses(clusterId, range.resolve(), filter, tz, signal), "insight", "items", "summary"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

/** 最近的调用（要 traces.read —— 有没有由调用方传进来）：与汇总同一套筛选 */
export function genaiCallsQuery(clusterId: string, range: WindowRange, filter: GenAIFilter, use: string, canReadTraces: boolean) {
  return queryOptions({
    queryKey: genaiKeys.calls(clusterId, range.key, filter, use),
    queryFn: ({ signal }) => listGenAICalls(clusterId, { ...range.resolve(), ...callsParamsOf(filter), ...(use ? { use } : {}), limit: 50 }, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: canReadTraces && clusterId !== "",
  });
}

/** 一次调用的每一步（段写完就不变，不轮询） */
export function genaiCallQuery(clusterId: string, traceId: string, spanId: string, service: string, canReadTraces: boolean) {
  return queryOptions({
    queryKey: genaiKeys.call(clusterId, traceId, spanId, service),
    queryFn: async ({ signal }) => withFields(await getGenAICall(clusterId, traceId, spanId, service, signal), "use", "steps"),
    staleTime: Infinity,
    enabled: canReadTraces && clusterId !== "" && traceId !== "" && service !== "",
  });
}

/**
 * 提示词和回答：用户点了「显示」才取（不预取、不轮询）。
 * 显示期间不重取；收起后立刻丢弃缓存（gcTime 0），再次「显示」重新向后端要——每次查看都经后端、都记审计。
 */
export function genaiContentQuery(clusterId: string, traceId: string, spanId: string, service: string, revealed: boolean) {
  return queryOptions({
    queryKey: genaiKeys.content(clusterId, traceId, spanId, service),
    queryFn: ({ signal }) => getGenAICallContent(clusterId, traceId, spanId, service, signal),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    enabled: revealed && clusterId !== "",
  });
}
