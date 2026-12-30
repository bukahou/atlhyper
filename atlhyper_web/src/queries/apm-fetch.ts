/**
 * 链路（APM）的读函数：调 api 层并解包（没有演示数据）。查询工厂（observe-apm.ts）只从这里取数。
 */
import type { TraceDetailView, APMTimePoint, CorrelationResult } from "@/types/model/apm";
import * as observeApi from "@/api/observe-apm";
import type { TraceListPayload, TraceTimeRangeQuery } from "@/api/observe-apm";
import type { TimeRangeParams } from "@/lib/time-range";
import type { CorrelationSubject, DurationSlice, OperationSort, OperationSubject, TraceFilter } from "@/types/observe-query";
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

/** 接口清单；sort 不给时按一共占用的时间 */
export async function getTraceOperations(clusterId: string, envGroup: string, sort: OperationSort, range: TimeRangeParams, signal?: AbortSignal) {
  return (await observeApi.getTraceOperations(clusterId, { ...(envGroup ? { env_group: envGroup } : {}), ...(sort ? { sort } : {}), ...toTimeRangeQuery(range) }, signal)).data;
}

const operationParams = (o: OperationSubject, range: TimeRangeParams) => ({
  service: o.service,
  ...(o.namespace ? { namespace: o.namespace } : {}),
  env: o.environment,
  operation: o.name,
  ...toTimeRangeQuery(range),
});

/** 一个接口的请求各花了多久 */
export async function getOperationLatency(clusterId: string, operation: OperationSubject, range: TimeRangeParams, signal?: AbortSignal) {
  return (await observeApi.getOperationLatency(clusterId, operationParams(operation, range), signal)).data;
}

/** 一个接口最慢的、失败的几个请求；给了 slice 时只要那一段耗时的 */
export async function getOperationRequests(clusterId: string, operation: OperationSubject, slice: DurationSlice | null, range: TimeRangeParams, signal?: AbortSignal) {
  return (await observeApi.getOperationRequests(clusterId, { ...operationParams(operation, range), ...(slice ? { min_ms: slice.fromMs, max_ms: slice.toMs } : {}) }, signal)).data;
}
