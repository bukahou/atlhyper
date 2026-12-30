import type { components } from "@/types/api.gen";

/** 新接口出错时的原因代码，由 api/openapi.yaml 生成 */
export type ViewErrorCode = components["schemas"]["ViewErrorCode"];

const VIEW_ERROR_CODES = [
  "invalid_params",
  "not_found",
  "cluster_offline",
  "upstream_timeout",
  "upstream_unavailable",
  "history_unavailable",
  "forbidden_field",
  "code_not_readable",
  "revision_unknown",
  "environment_required",
  "environment_unknown",
  "file_too_large",
  "code_host_limited",
  "plan_state",
  "owner_changed",
  "new_usual_changed",
  "plan_expired",
  "plan_superseded",
  "plan_incident_recovered",
  "plan_incident_changed",
  "plan_command_taken",
  "plan_not_to_verify",
  "target_busy",
  "argo_managed",
  "hpa_managed",
  "own_workload",
  "target_missing",
  "target_replaced",
  "suggestion_stale",
  "lower_unproven",
  "plan_result_pending",
  "postmortem_state",
  "postmortem_edited",
  "drafting",
  "internal",
  "no_snapshot",
  "not_collected",
  "bad_credentials",
  "account_locked",
  "analysis_not_configured",
  "rate_limited",
  "login_required",
  "session_expired",
  "source_locked",
  "account_disabled",
  "setup_code_invalid",
  "mail_code_invalid",
  "mail_not_configured",
  "mail_server_deployed",
  "password_proof_changed",
  "email_already_set",
  "reauth_required",
  "member_protected",
  "last_admin",
  "email_taken",
  "username_taken",
  "setup_codes_kept",
  "sessions_kept",
  "programs_kept",
  "connect_expired",
  "connect_prompt_changed",
  "connect_account_changed",
  "connect_invalid",
  "connect_program_unavailable",
  "session_replaced",
  "cannot_update",
] as const satisfies readonly ViewErrorCode[];

// 规格里新增的代码没加进上面的清单时编译不过（否则页面认不出它，出错时不说原因）
type MissingViewErrorCode = Exclude<ViewErrorCode, (typeof VIEW_ERROR_CODES)[number]>;
const viewErrorCodesComplete: [MissingViewErrorCode] extends [never] ? true : MissingViewErrorCode = true;
void viewErrorCodesComplete;

/** 后端说没有这个对象（404）。集群还没上报、这一轮没采到这一类也回 404，那两种是「不知道有没有」，不算 */
export function isNotFound(error: unknown): boolean {
  const status = (error as { response?: { status?: unknown } } | null)?.response?.status;
  const code = viewErrorCode(error);
  return status === 404 && code !== "no_snapshot" && code !== "not_collected";
}

/** 一份查询没取到（手上也没有上一份）。集群还没上报不算没取到：那是还没有数据 */
export function notFetched(query: { isError: boolean; data: unknown; error: unknown }): boolean {
  return query.isError && query.data === undefined && viewErrorCode(query.error) !== "no_snapshot";
}

/** 429 带的 Retry-After（秒，正整数）；没带或读不出时返回 null */
export function retryAfterSeconds(error: unknown): number | null {
  const raw = (error as { response?: { headers?: Record<string, unknown> } } | null)?.response?.headers?.["retry-after"];
  const n = typeof raw === "string" ? Number.parseInt(raw, 10) : typeof raw === "number" ? raw : NaN;
  return Number.isFinite(n) && n > 0 ? n : null;
}

/** 从请求错误里取出原因代码；不是带代码的出错响应时返回 null */
export function viewErrorCode(error: unknown): ViewErrorCode | null {
  const code = (error as { response?: { data?: { code?: unknown } } } | null)?.response?.data?.code;
  return typeof code === "string" && (VIEW_ERROR_CODES as readonly string[]).includes(code) ? (code as ViewErrorCode) : null;
}
