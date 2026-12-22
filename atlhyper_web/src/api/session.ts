/**
 * 网页登录的续期与退出（刷新令牌在 HttpOnly Cookie 里，浏览器自动带上；脚本读不到也不碰它）
 *
 * POST /api/v2/auth/session/refresh：换一对新令牌（访问令牌在响应体）
 * POST /api/v2/auth/session/logout：作废这次登录、清掉 Cookie
 *
 * 这两个请求不走 axios 实例：那里的拦截器发请求前要先拿访问令牌，自己换令牌时不能再绕回去。
 * 访问令牌的内存保管与「同一时刻只换一次」见 lib/session-token。
 */
import { env } from "@/config/env";
import type { components, operations } from "@/types/api.gen";
import { answeredByServer } from "@/lib/connection";
import { createSessionToken, type RefreshResult, type SessionData } from "@/lib/session-token";

type SessionHeaders = operations["refreshSession"]["parameters"]["header"] & operations["logoutSession"]["parameters"]["header"];

/** 防跨站的请求头：名字与取值由规格生成的类型核对 */
const SESSION_HEADERS: SessionHeaders = { "X-AtlHyper-Session": "1" };

/** 换不到的原因代码（规格的 ViewErrorCode）：只看代码，不看文字 */
export const SESSION_EXPIRED_CODE: components["schemas"]["ViewErrorCode"] = "session_expired";

function postSession(path: string): Promise<Response> {
  return fetch(`${env.apiUrl}${path}`, { method: "POST", headers: SESSION_HEADERS, credentials: "same-origin" });
}

/** 调刷新接口：401 + session_expired = 换不到（回到访客）；别的失败都算暂时换不了 */
export async function requestSessionRefresh(): Promise<RefreshResult> {
  try {
    const res = await postSession("/api/v2/auth/session/refresh");
    const body = (await res.json().catch(() => null)) as (components["schemas"]["SessionResponse"] & components["schemas"]["ViewError"]) | null;
    if (res.ok && body?.data) return { kind: "ok", session: body.data };
    if (res.status === 401 && body?.code === SESSION_EXPIRED_CODE) return { kind: "rejected" };
    return { kind: "failed", unreachable: !answeredByServer(res.status, body) };
  } catch {
    return { kind: "failed", unreachable: true };
  }
}

/** 退出登录：作废这次登录。没成功（服务端暂时作废不了、网络断）时为 false —— 登录仍有效，页面不该当成已退出 */
export async function logoutSession(): Promise<boolean> {
  try {
    return (await postSession("/api/v2/auth/session/logout")).ok;
  } catch {
    return false;
  }
}

/** 同一浏览器的几个标签页依次换令牌（Web Locks）；浏览器不支持时直接换（服务端对同一张令牌留了几十秒的宽限） */
function inTabLock<T>(run: () => Promise<T>): Promise<T> {
  const locks = typeof navigator !== "undefined" ? navigator.locks : undefined;
  // request 的回调返回 Promise 时，结果是它兑现后的值（类型声明写成了 Promise<Promise<T>>）
  return locks ? (locks.request("atlhyper-session-refresh", run) as unknown as Promise<T>) : run();
}

/** 登录态由 authStore 接上（这里不引用 store，免得循环引用） */
export interface SessionHooks {
  isLoggedIn: () => boolean;
  onRenewed: (session: SessionData) => void;
  onExpired: () => void;
}

let hooks: SessionHooks = { isLoggedIn: () => false, onRenewed: () => {}, onExpired: () => {} };
const expiredListeners = new Set<() => void>();

export function connectSession(next: SessionHooks) {
  hooks = next;
}

/** 登录过期（换不到新令牌）时通知；返回取消订阅 */
export function onSessionExpired(listener: () => void): () => void {
  expiredListeners.add(listener);
  return () => expiredListeners.delete(listener);
}

/** 全站唯一的访问令牌保管处 */
export const session = createSessionToken({
  requestRefresh: requestSessionRefresh,
  now: () => Date.now(),
  isLoggedIn: () => hooks.isLoggedIn(),
  onRenewed: (s) => hooks.onRenewed(s),
  onExpired: () => {
    hooks.onExpired();
    expiredListeners.forEach((listener) => listener());
  },
  withLock: inTabLock,
});
