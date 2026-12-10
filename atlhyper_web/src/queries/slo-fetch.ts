/**
 * SLO 的读函数：调 api 层并解包（没有演示数据）。查询工厂（observe-slo.ts、overview.ts）只从这里取数。
 */
import * as api from "@/api/slo";
import type {
  DomainSLOHistoryResponse,
  DomainSLOListResponseV2,
  LatencyDistributionResponse,
  SLODomainsParams,
  SLODomainHistoryParams,
  SLOLatencyParams,
} from "@/types/slo";

/** 域名 SLO 清单（按真实域名分组）+ 汇总 */
export async function getSLODomains(params: SLODomainsParams, signal?: AbortSignal): Promise<DomainSLOListResponseV2> {
  return (await api.getSLODomainsV2(params, signal)).data;
}

/** 某个域名的 SLO 历史（预算与延迟的趋势图用） */
export async function getSLODomainHistory(
  params: SLODomainHistoryParams,
  signal?: AbortSignal,
): Promise<DomainSLOHistoryResponse> {
  return (await api.getSLODomainHistory(params, signal)).data;
}

/** 某个域名在查看窗口里的 5xx（与 4xx）按时间的分布 */
export async function getSLODomainErrors(params: SLODomainHistoryParams, signal?: AbortSignal): Promise<api.SLODomainErrors> {
  return (await api.getSLODomainErrors(params, signal)).data;
}

/** 某个域名的延迟分布（桶 + 方法分布 + 状态码分布） */
export async function getSLOLatencyDistribution(
  params: SLOLatencyParams,
  signal?: AbortSignal,
): Promise<LatencyDistributionResponse> {
  return (await api.getSLOLatencyDistribution(params, signal)).data;
}

// ============================================================
// 写操作 —— 一律走真实接口（没有演示数据）
// ============================================================

export { upsertSLOTarget } from "@/api/slo";
