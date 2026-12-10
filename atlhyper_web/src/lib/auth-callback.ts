/**
 * 外部身份登录回调：解析 URL 片段
 *
 * 后端回调成功后 302 到 /auth/callback#ok=1&next=<应用内路径>（登录已建在 HttpOnly Cookie 里，地址里⛔ 不带令牌），
 * 失败时 /auth/callback#error=<原因码>。片段不发往服务器、不进访问日志。
 */

import { safeReturnPath } from "@/ui/paths";

const AUTH_CALLBACK_REASONS = [
  "cancelled", "state", "upstream", "disabled", "rejected", "application",
] as const;
type AuthCallbackReason = (typeof AUTH_CALLBACK_REASONS)[number];

export type AuthCallbackResult =
  | { kind: "success"; next: string }
  | { kind: "error"; reason: AuthCallbackReason };

export function parseAuthCallbackFragment(hash: string): AuthCallbackResult {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  if (params.get("ok") === "1") return { kind: "success", next: safeReturnPath(params.get("next")) };

  const reason = params.get("error") ?? "";
  return {
    kind: "error",
    reason: (AUTH_CALLBACK_REASONS as readonly string[]).includes(reason)
      ? (reason as AuthCallbackReason)
      : "application",
  };
}
