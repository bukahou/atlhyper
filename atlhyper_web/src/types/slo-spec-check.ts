/**
 * 编译期核对：规格生成的 SLO 入口列表类型能当手写类型用（后端改了字段而这边没跟上时类型检查不过）。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { DomainSLOHistoryResponse, DomainSLOListResponseV2, LatencyDistributionResponse } from "./slo";

export const sloDomainsFromSpec = (x: components["schemas"]["SLOV2SLODomainsResponseV2"]): DomainSLOListResponseV2 => x;
export const sloHistoryFromSpec = (x: components["schemas"]["SLOV2SLODomainHistoryResponse"]): DomainSLOHistoryResponse => x;
export const sloLatencyFromSpec = (x: components["schemas"]["SLOV2LatencyDistributionResponse"]): LatencyDistributionResponse => x;
