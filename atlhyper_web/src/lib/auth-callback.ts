/**
 * 外部登录回来：解析 URL 片段
 *
 * 后端 302 到 /auth/callback#ok=1&next=<应用内路径>（登录已建在 HttpOnly Cookie 里，地址里⛔ 不带令牌），
 * 失败时 /auth/callback#error=<原因码>&next=<应用内路径>。片段不发往服务器、不进访问日志。
 */

import type { components } from "@/types/api.gen";
import { safeReturnPath } from "@/ui/paths";

export type ExternalLoginFailure = components["schemas"]["ExternalLoginFailureReason"];

/** 规格里的全部原因码（键由规格生成的类型核对，少一个、多一个都编译不过） */
const REASONS: Record<ExternalLoginFailure, true> = {
  cancelled: true, state: true, upstream: true, unavailable: true, banned: true, not_admitted: true, internal: true,
  applied: true, awaiting_approval: true, rejected: true, too_many_applicants: true,
};

/** 账号是对的，只是还没进得来（等批准、没有通过）：页面另写明用的是哪个账号，手里常有几个 */
export const heldForApproval = (reason: ExternalLoginFailure): boolean => reason === "applied" || reason === "awaiting_approval" || reason === "rejected";

export type AuthCallbackResult =
  | { kind: "success"; next: string }
  | { kind: "error"; reason: ExternalLoginFailure; next: string };

const isReason = (raw: string | null): raw is ExternalLoginFailure => raw !== null && Object.hasOwn(REASONS, raw);

/** 认不出的原因码（含什么都没带）按 internal 说；next 只认本站的页面 */
export function parseAuthCallbackFragment(hash: string): AuthCallbackResult {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const next = safeReturnPath(params.get("next"));
  if (params.get("ok") === "1") return { kind: "success", next };
  const reason = params.get("error");
  return { kind: "error", reason: isReason(reason) ? reason : "internal", next };
}
