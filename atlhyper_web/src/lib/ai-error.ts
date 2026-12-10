/**
 * AI 调用失败 → 可操作的提示文案
 *
 * 后端以稳定错误码返回失败原因（atlhyper_master_v2/gateway/handler/aiops/ai_error.go），
 * 前端只做「码 → i18n 文案」映射；未知码退回通用文案。
 */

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
  analysisInterrupted: string;
}

/** 错误码 → 文案（HTTP 响应的 code、深度分析状态的 errorCode、对话流错误分段的 code 同一套） */
export function aiCodeMessage(code: string | undefined, texts: AIErrorTexts): string {
  return aiKnownCodeMessage(code, texts) ?? texts.analysisFailed;
}

/** 认得的错误码 → 文案；认不得返回 undefined（由调用方决定兜底） */
export function aiKnownCodeMessage(code: string | undefined, texts: AIErrorTexts): string | undefined {
  switch (code) {
    case "ai_role_unassigned":
      return texts.errorRoleUnassigned;
    case "ai_budget_exhausted":
      return texts.errorBudgetExhausted;
    case "ai_config":
      return texts.errorConfig;
    case "ai_auth":
      return texts.errorAuth;
    case "ai_rate_limited":
      return texts.errorRateLimited;
    case "ai_unreachable":
      return texts.errorUnreachable;
    case "ai_interrupted":
      return texts.errorInterrupted;
    case "ai_refused":
      return texts.errorRefused;
    case "ai_upstream":
      return texts.errorUpstream;
    case "ai_bad_request":
      return texts.errorBadRequest;
    case "ai_timeout":
      return texts.errorTimeout;
    case "ai_no_report":
      return texts.errorNoReport;
    case "ai_report_rejected":
      return texts.errorReportRejected;
    case "analysis_interrupted":
      return texts.analysisInterrupted;
    default:
      return undefined;
  }
}
