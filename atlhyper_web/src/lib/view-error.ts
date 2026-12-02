import type { components } from "@/types/api.gen";

/** 新接口出错时的原因代码，由 api/openapi.yaml 生成 */
export type ViewErrorCode = components["schemas"]["ViewErrorCode"];

const VIEW_ERROR_CODES = [
  "invalid_params",
  "not_found",
  "cluster_offline",
  "upstream_timeout",
  "upstream_unavailable",
  "forbidden_field",
  "plan_state",
  "target_busy",
  "postmortem_state",
  "drafting",
  "internal",
  "no_snapshot",
  "bad_credentials",
  "account_locked",
  "analysis_not_configured",
] as const satisfies readonly ViewErrorCode[];

/** 从请求错误里取出原因代码；不是带代码的出错响应时返回 null */
export function viewErrorCode(error: unknown): ViewErrorCode | null {
  const code = (error as { response?: { data?: { code?: unknown } } } | null)?.response?.data?.code;
  return typeof code === "string" && (VIEW_ERROR_CODES as readonly string[]).includes(code) ? (code as ViewErrorCode) : null;
}
