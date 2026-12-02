/**
 * 编译期核对：原前缀分发的几个接口（链路详情、服务时序、指令状态、对话消息、节点历史）规格生成的类型能当手写类型用。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { APMServiceSeriesResponse, TraceDetail, TraceDetailView } from "@/types/model/apm";
import type { Message } from "@/types/ai-chat";
import type { CommandStatus } from "./commands";
import type { BudgetUpdateRequest, ProviderUpdateRequest } from "./ai-provider";

type S = components["schemas"];

export const traceDetailFromSpec = (x: S["APMTraceDetail"]): TraceDetail => x;
export const traceDetailViewFromSpec = (x: S["APMTraceDetailView"]): TraceDetailView => x;
export const serviceSeriesFromSpec = (x: S["APMServiceSeriesResponse"]["data"]): APMServiceSeriesResponse => x;
export const commandStatusFromSpec = (x: S["CmdStatus"]): CommandStatus => x;
export const messageFromSpec = (x: S["AIChatMessage"]): Message => x;
export const nodeHistoryFromSpec = (x: S["NMNodeMetricsHistoryResponse"]): { nodeName: string; start: string; end: string; data: Record<string, { timestamp: string; value: number }[]> } => x;
// 请求方向：前端发的能当规格的请求体
export const providerUpdateToSpec = (x: ProviderUpdateRequest): S["AIProviderUpdateRequest"] => x;
export const budgetUpdateToSpec = (x: BudgetUpdateRequest): S["AIRoleBudgetUpdate"] => x;
