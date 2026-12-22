/**
 * AI 调用失败 → 可操作的提示文案
 *
 * 后端以稳定错误码返回失败原因（码的清单只在后端 ai.ErrorCodes 定义，经规格的 AIErrorCode 生成类型），
 * 前端只做「码 → i18n 文案」映射；未知码退回通用文案。
 */
import type { components } from "@/types/api.gen";

/** 后端的 AI 错误码（规格生成） */
export type AIErrorCode = components["schemas"]["AIErrorCode"];

interface AIErrorTexts {
  analysisFailed: string;
  errorRoleUnassigned: string;
  errorBudgetExhausted: string;
  errorConfig: string;
  errorAuth: string;
  errorRateLimited: string;
  errorUnreachable: string;
  errorInterrupted: string;
  errorRefused: string;
  errorUpstream: string;
  errorBadRequest: string;
  errorTimeout: string;
  errorNoReport: string;
  errorReportRejected: string;
  errorCooldown: string;
  errorBackgroundBusy: string;
  errorOutputTruncated: string;
  errorInputBudget: string;
  analysisInterrupted: string;
}

/** 每个错误码用哪条文案：Record 要求规格里的码一个不漏 */
const codeTexts: Record<AIErrorCode, keyof AIErrorTexts> = {
  ai_role_unassigned: "errorRoleUnassigned",
  ai_budget_exhausted: "errorBudgetExhausted",
  ai_config: "errorConfig",
  ai_auth: "errorAuth",
  ai_rate_limited: "errorRateLimited",
  ai_timeout: "errorTimeout",
  ai_unreachable: "errorUnreachable",
  ai_interrupted: "errorInterrupted",
  ai_refused: "errorRefused",
  ai_bad_request: "errorBadRequest",
  ai_upstream: "errorUpstream",
  ai_no_report: "errorNoReport",
  ai_report_rejected: "errorReportRejected",
  ai_cooldown: "errorCooldown",
  ai_background_busy: "errorBackgroundBusy",
  ai_output_truncated: "errorOutputTruncated",
  ai_input_budget: "errorInputBudget",
};

/** 错误码 → 文案（HTTP 响应的 code、深度分析状态的 errorCode、对话流错误分段的 code 同一套） */
export function aiCodeMessage(code: string | undefined, texts: AIErrorTexts): string {
  return aiKnownCodeMessage(code, texts) ?? texts.analysisFailed;
}

/** 认得的错误码 → 文案；认不得返回 undefined（由调用方决定兜底） */
export function aiKnownCodeMessage(code: string | undefined, texts: AIErrorTexts): string | undefined {
  if (code === "analysis_interrupted") return texts.analysisInterrupted;
  if (code === undefined || !Object.hasOwn(codeTexts, code)) return undefined;
  return texts[codeTexts[code as AIErrorCode]];
}
