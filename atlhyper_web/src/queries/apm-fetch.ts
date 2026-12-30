/**
 * 链路（APM）的读函数：调 api 层并解包（没有演示数据）。查询工厂（observe-apm.ts）只从这里取数。
 */
import type { TraceDetailView, APMTimePoint, CorrelationResult } from "@/types/model/apm";
import * as observeApi from "@/api/observe-apm";
import type { TraceListPayload, TraceTimeRangeQuery } from "@/api/observe-apm";
import type { TimeRangeParams } from "@/lib/time-range";
import type { CorrelationSubject, TraceFilter } from "@/types/observe-query";
import { withFields } from "@/lib/unreadable";

/** 「最近 15 分钟」：快照覆盖的默认窗口，也是没有相对范围时趋势图退回的窗口 */
const DEFAULT_RECENT_WINDOW = "15m";

function toTimeRangeQuery(range: TimeRangeParams): TraceTimeRangeQuery {
  return {
    ...(range.since ? { time_range: range.since } : {}),
    ...(range.startTime ? { start_time: range.startTime } : {}),
    ...(range.endTime ? { end_time: range.endTime } : {}),
  };
}

/** 时间范围字符串（"30m" / "6h" / "2d"）→ 分钟数；认不出来时按 60 分钟 */
export function timeRangeToMinutes(timeRange: string): number {
  const match = timeRange.match(/^(\d+)(m|h|d)$/);
  if (!match) return 60;
  const amount = parseInt(match[1], 10);
  switch (match[2]) {
    case "m": return amount;
    case "h": return amount * 60;
    default: return amount * 24 * 60;
  }
}

/** 链路列表（内容级数据，需要 traces.read） */
export async function queryTraces(
  clusterId: string,
  filter: TraceFilter,
  range: TimeRangeParams,
  signal?: AbortSignal,
): Promise<TraceListPayload> {
  const response = await observeApi.getTracesList(
    clusterId,
    {
      service: filter.service,
      namespace: filter.namespace,
      env: filter.env,
      env_group: filter.envGroup || undefined,
      operation: filter.operation,
      min_duration: filter.minDurationMs ? String(filter.minDurationMs) : undefined,
      limit: filter.limit,
      status_code: filter.statusCode,
      method: filter.method,
      sort: filter.sort,
      problems: filter.problems,
      ...toTimeRangeQuery(range),
    },
    signal,
  );
  return response.data.data;
}

/** 链路详情（内容级数据，需要 traces.read）。后端没有返回内容时为 null */
export async function getTraceDetail(clusterId: string, traceId: string, signal?: AbortSignal): Promise<TraceDetailView | null> {
  const detail = withFields((await observeApi.getTraceDetail(clusterId, traceId, signal)).data, "data").data;
  return detail ? withFields(detail, "flow", "spans") : null;
}

/** 服务的时序趋势（scope 限定命名空间与环境）。端点只支持「最近 N 分钟」，所以只用相对范围；绝对范围时退回默认窗口 */
export async function getServiceTimeSeries(
  clusterId: string,
  serviceName: string,
  range: TimeRangeParams,
  scope: observeApi.ServiceSeriesScope,
  signal?: AbortSignal,
): Promise<APMTimePoint[]> {
  const minutes = timeRangeToMinutes(range.since || DEFAULT_RECENT_WINDOW);
  return (await observeApi.getAPMServiceSeries(clusterId, serviceName, minutes, scope, signal)).data.data?.points || [];
}

/** 相关性分析（读的是链路属性，需要 traces.read）。没有结果时为 null */
export async function getCorrelations(
  clusterId: string,
  subject: CorrelationSubject,
  range: TimeRangeParams,
  signal?: AbortSignal,
): Promise<CorrelationResult | null> {
  const response = await observeApi.getTracesCorrelations(
    clusterId,
    {
      service: subject.serviceName,
      namespace: subject.namespace,
      env: subject.env,
      env_group: subject.envGroup || undefined,
      operation: subject.operation,
      mode: subject.correlationMode,
      ...toTimeRangeQuery(range),
    },
    signal,
  );
  return withFields(response.data, "data").data || null;
}

// ============================================================
// 客户端计算函数 — 从已加载的真实数据派生
// ============================================================

/** 链路页顶上的四个数；service 为空时后端取请求最多的服务 */
export async function getTracesOverview(clusterId: string, service: string, envGroup: string, range: TimeRangeParams, signal?: AbortSignal) {
  return (await observeApi.getTracesOverview(clusterId, service, envGroup, toTimeRangeQuery(range), signal)).data;
}
