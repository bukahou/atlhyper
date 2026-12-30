/**
 * 日志的读函数：调 api 层并解包（没有演示数据）。查询工厂（observe-logs.ts）只从这里取数。
 * 这里不判断权限：日志正文需要 logs.read，由查询工厂的 enabled 把关（没有权限就不发请求）。
 */
import * as observeApi from "@/api/observe-logs";
import type { LogQueryResult, LogHistogramResult } from "@/types/model/log";
import type { LogHistogramParams, LogQueryParams } from "@/types/observe-query";
import { listField } from "@/lib/unreadable";

/** 后端的多选筛选目前只支持单值：恰好选了一个才下推，否则不过滤 */
function singleSelected(values?: string[]): string | undefined {
  return values?.length === 1 ? values[0] : undefined;
}

/** 查询日志（列表 + 分面，不含直方图） */
export async function queryLogs(
  clusterId: string,
  params: LogQueryParams,
  signal?: AbortSignal,
): Promise<LogQueryResult> {
  const response = await observeApi.queryLogs(
    {
      cluster_id: clusterId,
      query: params.search,
      level: singleSelected(params.severities),
      service: singleSelected(params.services),
      namespace: params.namespace,
      env: params.env,
      env_group: params.envGroup || undefined,
      scope: singleSelected(params.scopes),
      kind: params.kind,
      limit: params.limit,
      offset: params.offset,
      since: params.since,
      start_time: params.startTime,
      end_time: params.endTime,
      trace_id: params.traceId,
      span_id: params.spanId,
    },
    signal,
  );

  const page = response.data.data;
  return {
    logs: listField(page?.logs),
    total: page?.total || 0,
    facets: page?.facets || { services: [], severities: [], scopes: [] },
    window: page?.window ?? null,
    nextOffset: page?.nextOffset ?? null,
    maxRows: page?.maxRows,
    containerLogs: page?.containerLogs,
  };
}

/**
 * 查询日志直方图（独立 ClickHouse 聚合，~30 桶）
 * 直接调用 /histogram 端点获取服务端预聚合数据
 */
export async function queryLogHistogram(
  clusterId: string,
  params: LogHistogramParams,
  signal?: AbortSignal,
): Promise<LogHistogramResult> {
  const response = await observeApi.getLogsHistogram(
    {
      cluster_id: clusterId,
      query: params.search,
      level: singleSelected(params.severities),
      service: singleSelected(params.services),
      namespace: params.namespace,
      env: params.env,
      env_group: params.envGroup || undefined,
      scope: singleSelected(params.scopes),
      kind: params.kind,
      since: params.since,
      start_time: params.startTime,
      end_time: params.endTime,
    },
    signal,
  );

  const histogram = response.data.data;
  return {
    buckets: listField(histogram?.buckets),
    intervalMs: histogram?.intervalMs || 0,
    points: histogram?.points,
    total: histogram?.total,
    levels: histogram?.levels,
    services: histogram?.services,
    namespaces: histogram?.namespaces,
    environments: histogram?.environments,
    containerLogs: histogram?.containerLogs,
    sources: histogram?.sources,
    window: histogram?.window,
  };
}

/** 日志摘要（最近 5 分钟的计数） */
export async function getLogsSummary(clusterId: string, signal?: AbortSignal) {
  return (await observeApi.getLogsSummary(clusterId, signal)).data.data;
}
