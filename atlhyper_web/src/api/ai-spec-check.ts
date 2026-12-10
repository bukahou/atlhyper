/**
 * 编译期核对：规格生成的 AI 设置、预算、对话类型能当手写类型用（后端改了字段而这边没跟上时类型检查不过）。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { Conversation } from "@/types/ai-chat";
import type { AIProvider, AISettings, ProviderListResponse, RoleBudget } from "./ai-provider";

type S = components["schemas"];

export const providerFromSpec = (x: S["AIProvider"]): AIProvider => x;
export const providerListFromSpec = (x: S["AIProviderListResponse"]): ProviderListResponse => x;
export const aiSettingsFromSpec = (x: S["AISettings"]): AISettings => x;
export const roleBudgetFromSpec = (x: S["AIRoleBudget"]): RoleBudget => x;
export const conversationFromSpec = (x: S["AIConversation"]): Conversation => x;
export const analyzeFromSpec = (x: S["AIAnalyzeAccepted"]): { message: string; alreadyRunning: boolean } => x;
