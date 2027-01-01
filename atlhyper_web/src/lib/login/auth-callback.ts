/**
 * 外部登录回来：解析 URL 片段
 *
 * 后端 302 到 /auth/callback#ok=1&next=<应用内路径>（登录已建在 HttpOnly Cookie 里，地址里⛔ 不带令牌），
 * 失败时 /auth/callback#error=<原因码>&next=<应用内路径>。片段不发往服务器、不进访问日志。
 */

import type { components } from "@/types/api.gen";
import { safeReturnPath } from "@/lib/paths";

export type ExternalLoginFailure = components["schemas"]["ExternalLoginFailureReason"];

/** 规格里的全部原因码（键由规格生成的类型核对，少一个、多一个都编译不过） */
const REASONS: Record<ExternalLoginFailure, true> = {
  cancelled: true, state: true, upstream: true, unavailable: true, banned: true, not_admitted: true, internal: true,
  not_listed: true, registered_with_password: true, registered_with_external: true, email_changed: true,
};

/** 登录本身是对的，没进来是因为名单（或停用）：页面可以写明用的是哪个账号，手里常有几个 */
export const knowsAccount = (reason: ExternalLoginFailure): boolean =>
  ["banned", "not_admitted", "not_listed", "registered_with_password", "registered_with_external", "email_changed"].includes(reason);

export type AuthCallbackResult =
  | { kind: "success"; next: string }
  | { kind: "error"; reason: ExternalLoginFailure; next: string; /** 这个邮箱当时用哪一家注册的（registered_with_external） */ registeredWith?: string };

const isReason = (raw: string | null): raw is ExternalLoginFailure => raw !== null && Object.hasOwn(REASONS, raw);

/** 认不出的原因码（含什么都没带）按 internal 说；next 只认本站的页面 */
export function parseAuthCallbackFragment(hash: string): AuthCallbackResult {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const next = safeReturnPath(params.get("next"));
  if (params.get("ok") === "1") return { kind: "success", next };
  const reason = params.get("error");
  const registeredWith = reason === "registered_with_external" ? params.get("registeredWith") : null;
  return { kind: "error", reason: isReason(reason) ? reason : "internal", next, ...(registeredWith && { registeredWith }) };
}
