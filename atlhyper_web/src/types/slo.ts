/**
 * SLO 页的类型：响应都由规格生成（api/openapi.yaml），这里只起短名字；下面是请求参数。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

/** 一个网址：达标与否、还能错多少、和目标比的读数按它的目标窗口；summary 是顶栏所选那一段的；probe 是从外面打开的结果 */
export type DomainSLOV2 = Schemas["SLOV2DomainSLOResponseV2"];
export type DomainSLOListResponseV2 = Schemas["SLOV2SLODomainsResponseV2"];
export type SLOSummary = Schemas["SLOV2SLOSummary"];
export type DomainSLOHistoryResponse = Schemas["SLOV2SLODomainHistoryResponse"];
export type LatencyDistributionResponse = Schemas["SLOV2LatencyDistributionResponse"];

// 延迟分布请求参数
export interface SLOLatencyParams {
  clusterId: string;
  domain: string;
  timeRange?: string;
}

// API 请求参数
export interface SLODomainsParams {
  clusterId?: string;
  timeRange?: string;  // 直接指定一档：1h | 6h | 24h | 3d | 7d（不影响 SLO 目标窗口）
  /** 顶栏的时间范围（后端换成能盖住它的一档，并在 windowNote 说明） */
  since?: string;
  from?: string;
  to?: string;
  /** 只要这一组环境的；空串、不给 = 全部 */
  envGroup?: string;
}

export interface SLODomainHistoryParams {
  clusterId: string;
  host: string;
  timeRange?: string;
}

export interface SLOTargetCreateParams {
  clusterId: string;
  host: string;
  windowDays: number;
  availabilityTarget: number;
  p95LatencyTarget: number;
}
