/**
 * SLO 监控 API
 */

import { get, put } from "./request";
import type { components } from "@/types/api.gen";
import type {
  DomainSLOListResponseV2,
  DomainSLOHistoryResponse,
  LatencyDistributionResponse,
  SLODomainsParams,
  SLODomainHistoryParams,
  SLOLatencyParams,
  SLOTargetCreateParams,
} from "@/types/slo";

/**
 * 获取域名 SLO 列表 (V2 - 按真实域名分组)
 * 返回 domain -> routes 层级结构
 */
export const getSLODomainsV2 = (params?: SLODomainsParams, signal?: AbortSignal) => {
  return get<DomainSLOListResponseV2>(
    "/api/v2/slo/domains/v2",
    { cluster_id: params?.clusterId, time_range: params?.timeRange, since: params?.since, from: params?.from, to: params?.to, env_group: params?.envGroup || undefined },
    signal,
  );
};

/**
 * 获取域名 SLO 历史数据
 */
export const getSLODomainHistory = (params: SLODomainHistoryParams, signal?: AbortSignal) => {
  return get<DomainSLOHistoryResponse>(
    "/api/v2/slo/domains/history",
    { cluster_id: params.clusterId, host: params.host, time_range: params.timeRange },
    signal,
  );
};

export type SLODomainErrors = components["schemas"]["SLODomainErrorsResponse"];
export type SLOErrorBucket = components["schemas"]["SLOErrorBucket"];

/** 入口在查看窗口里的 5xx（与 4xx）按时间的分布 */
export const getSLODomainErrors = (params: SLODomainHistoryParams, signal?: AbortSignal) => {
  return get<SLODomainErrors>("/api/v2/slo/domains/errors", { cluster_id: params.clusterId, host: params.host, time_range: params.timeRange }, signal);
};

/**
 * 获取域名延迟分布（bucket + 方法分布 + 状态码分布）
 */
export const getSLOLatencyDistribution = (params: SLOLatencyParams, signal?: AbortSignal) => {
  return get<LatencyDistributionResponse>(
    "/api/v2/slo/domains/latency",
    { cluster_id: params.clusterId, domain: params.domain, time_range: params.timeRange },
    signal,
  );
};

/**
 * 创建/更新 SLO 目标
 */
export const upsertSLOTarget = (params: SLOTargetCreateParams) => {
  return put<{ status: "ok" }>("/api/v2/slo/targets", {
    clusterId: params.clusterId,
    host: params.host,
    windowDays: params.windowDays,
    availabilityTarget: params.availabilityTarget,
    p95LatencyTarget: params.p95LatencyTarget,
  } satisfies components["schemas"]["SLOV2UpdateSLOTargetRequest"]);
};
