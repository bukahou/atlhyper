/**
 * 编译期核对：规格生成的日志、链路类型能当手写类型用（后端改了字段而这边没跟上时类型检查不过）。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { LogQueryResponse, LogsSummary } from "@/api/observe-logs";
import type { TraceListPayload } from "@/api/observe-apm";
import type { LogHistogramResult } from "./model/log";
import type { CorrelationResult } from "./model/apm";

type S = components["schemas"];

export const logQueryFromSpec = (x: S["LogQueryResult"]): LogQueryResponse => x;
export const logHistogramFromSpec = (x: S["LogHistogramResult"]): LogHistogramResult => x;
export const logSummaryFromSpec = (x: S["LogSummary"]): LogsSummary => x;
export const traceListFromSpec = (x: S["APMTraceList"]): TraceListPayload => x;
export const correlationFromSpec = (x: S["APMCorrelationResult"]): CorrelationResult => x;
