/**
 * 网页登录的续期与退出（刷新令牌在 HttpOnly Cookie 里，浏览器自动带上；脚本读不到也不碰它）
 *
 * POST /api/v2/auth/session/refresh：换一对新令牌（访问令牌在响应体）
 * POST /api/v2/auth/session/logout：作废这次登录、清掉 Cookie
 *
 * 这两个请求不走 axios 实例：那里的拦截器发请求前要先拿访问令牌，自己换令牌时不能再绕回去。
 * 访问令牌的内存保管与「同一时刻只换一次」见 lib/login/session-token。
 */
import axios, { type AxiosResponse } from "axios";
import { env } from "@/config/env";
import type { components, operations } from "@/types/api.gen";
import { answeredByServer } from "@/lib/connection";
import { createSessionToken, type RefreshResult, type SessionData, type SignInAgain } from "@/lib/login/session-token";

type SessionHeaders = operations["refreshSession"]["parameters"]["header"] & operations["logoutSession"]["parameters"]["header"];

/** 防跨站的请求头：名字与取值由规格生成的类型核对 */
const SESSION_HEADERS: SessionHeaders = { "X-AtlHyper-Session": "1" };

/** 换不到的原因代码（规格的 ViewErrorCode）：只看代码，不看文字 */
export const SESSION_EXPIRED_CODE: components["schemas"]["ViewErrorCode"] = "session_expired";

function postSession(path: string): Promise<Response> {
  return fetch(`${env.apiUrl}${path}`, { method: "POST", headers: SESSION_HEADERS, credentials: "same-origin" });
}

/** 登录刚在同一个浏览器里换成了新的一条（别的标签页确认了身份）：新的 Cookie 可能还在路上 */
const SESSION_REPLACED_CODE: components["schemas"]["ViewErrorCode"] = "session_replaced";
/** 等新的 Cookie 到，最多再试几次、每次隔多久。都不行就是没收到（那一次的回答丢了）：当成登录失效 */
const REPLACED_RETRIES = 3;
const REPLACED_WAIT_MS = 700;

/** 调刷新接口：401 + session_expired = 换不到（回到访客）；别的失败都算暂时换不了 */
export async function requestSessionRefresh(retriesLeft = REPLACED_RETRIES): Promise<RefreshResult> {
  try {
    const res = await postSession("/api/v2/auth/session/refresh");
    const body = (await res.json().catch(() => null)) as (components["schemas"]["SessionResponse"] & components["schemas"]["ViewError"] & Pick<components["schemas"]["SessionEndedFailure"], "signInAgain">) | null;
    if (res.ok && body?.data) return { kind: "ok", session: body.data };
    if (res.status === 409 && body?.code === SESSION_REPLACED_CODE) {
      if (retriesLeft === 0) return { kind: "rejected" };
      await new Promise((resolve) => setTimeout(resolve, REPLACED_WAIT_MS));
      return requestSessionRefresh(retriesLeft - 1);
    }
    if (res.status === 401 && body?.code === SESSION_EXPIRED_CODE) return { kind: "rejected", signInAgain: body.signInAgain };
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

/** 交密码、交设定码的请求等多久：码只能用一次，页面先放弃而服务端做完了的话，再交一次就成了「用过了」 */
export const CREDENTIALS_TIMEOUT_MS = 30_000;

/** 带着给的访问令牌交一次，不经 axios 实例（见 exchangeSession） */
export function postAs<T>(path: string, body: object, accessToken: string): Promise<AxiosResponse<T>> {
  return axios.post<T>(`${env.apiUrl}${path}`, body, { timeout: CREDENTIALS_TIMEOUT_MS, headers: { Authorization: `Bearer ${accessToken}` } });
}

/**
 * 做一件会让现在的登录不再算数的事（确认是本人、改密码）；request 用给它的访问令牌发请求，next 从回答里取出新的登录（null = 没有新的，
 * 就此结束）。不走 axios 实例：那里的拦截器发请求前会去取令牌、遇到登录过期会去续期，而这时续期正排在它后面。
 * 登录已失效时先换一次令牌再试一次
 */
export async function exchangeSession<T>(request: (accessToken: string) => Promise<AxiosResponse<T>>, next: (answer: T) => SessionData | null): Promise<T> {
  const send = () =>
    session.exchange(async (accessToken) => {
      const { data } = await request(accessToken);
      return { result: data, session: next(data) };
    });
  try {
    return await send();
  } catch (error) {
    const expired = axios.isAxiosError<{ code?: string }>(error) && error.response?.status === 401 && error.response.data?.code === SESSION_EXPIRED_CODE;
    if (!expired || !(await session.renew().catch(() => null))) throw error;
    return send();
  }
}

/** 登录态由 authStore 接上（这里不引用 store，免得循环引用） */
export interface SessionHooks {
  isLoggedIn: () => boolean;
  onRenewed: (session: SessionData) => void;
  onExpired: (signInAgain?: SignInAgain) => void;
}

let hooks: SessionHooks = { isLoggedIn: () => false, onRenewed: () => {}, onExpired: () => {} };
const expiredListeners = new Set<() => void>();

export function connectSession(next: SessionHooks) {
  hooks = next;
}

/** 登录结束（换不到新令牌、改了密码）时通知；返回取消订阅 */
export function onSessionExpired(listener: () => void): () => void {
  expiredListeners.add(listener);
  return () => expiredListeners.delete(listener);
}

/** 全站唯一的访问令牌保管处 */
export const session = createSessionToken({
  requestRefresh: () => requestSessionRefresh(),
  now: () => Date.now(),
  isLoggedIn: () => hooks.isLoggedIn(),
  onRenewed: (s) => hooks.onRenewed(s),
  onExpired: (signInAgain) => {
    hooks.onExpired(signInAgain);
    expiredListeners.forEach((listener) => listener());
  },
  withLock: inTabLock,
});
