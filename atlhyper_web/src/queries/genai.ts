/**
 * AI 应用页的取数。时间范围跟顶栏：缓存键用范围本身（预设名或自定义的起止），取数时才换成 from / to
 * （见 ui/ai-apps/range.ts），这样同一个预设的缓存不会因为「现在」每次都变而作废。
 */
import { queryOptions } from "@tanstack/react-query";
import { getGenAICall, getGenAICallContent, getGenAIUses, listGenAICalls, type GenAIWindow } from "@/api/genai";
import { REFRESH } from "./refresh";
import { genaiKeys } from "./keys";

/** 时间范围：key 进缓存键，resolve 在取数那一刻给出起止 */
export interface GenAIRange {
  key: string;
  resolve: () => GenAIWindow;
}

export function genaiUsesQuery(clusterId: string, range: GenAIRange) {
  return queryOptions({
    queryKey: genaiKeys.uses(clusterId, range.key),
    queryFn: ({ signal }) => getGenAIUses(clusterId, range.resolve(), signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

/** 最近的调用（要 traces.read —— 有没有由调用方传进来） */
export function genaiCallsQuery(clusterId: string, range: GenAIRange, service: string, use: string, canReadTraces: boolean) {
  return queryOptions({
    queryKey: genaiKeys.calls(clusterId, range.key, service, use),
    queryFn: ({ signal }) => listGenAICalls(clusterId, { ...range.resolve(), ...(service ? { service } : {}), ...(use ? { use } : {}), limit: 50 }, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: canReadTraces && clusterId !== "",
  });
}

/** 一次调用的每一步（段写完就不变，不轮询） */
export function genaiCallQuery(clusterId: string, traceId: string, spanId: string, service: string, canReadTraces: boolean) {
  return queryOptions({
    queryKey: genaiKeys.call(clusterId, traceId, spanId, service),
    queryFn: ({ signal }) => getGenAICall(clusterId, traceId, spanId, service, signal),
    staleTime: Infinity,
    enabled: canReadTraces && clusterId !== "" && traceId !== "" && service !== "",
  });
}

/** 提示词和回答：用户点了「显示」才取（每次查看都记审计，不预取、不轮询） */
export function genaiContentQuery(clusterId: string, traceId: string, spanId: string, service: string, revealed: boolean) {
  return queryOptions({
    queryKey: genaiKeys.content(clusterId, traceId, spanId, service),
    queryFn: ({ signal }) => getGenAICallContent(clusterId, traceId, spanId, service, signal),
    staleTime: Infinity,
    retry: false,
    enabled: revealed && clusterId !== "",
  });
}
