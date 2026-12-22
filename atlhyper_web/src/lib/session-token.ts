/**
 * 网页登录的访问令牌：只放在内存里（⛔ 不存 localStorage），快到期就用刷新接口换一张新的。
 *
 * 刷新令牌在 HttpOnly Cookie 里，脚本读不到也不必读：换令牌时浏览器自动带上。
 * - 同一时刻只发一次刷新，其余请求等它（几个请求一起到期时不会各换一次）
 * - 换不到（rejected：登录已过期、退出、作废）→ 回到访客，onExpired 只调一次
 * - 暂时换不了（failed：服务端出错、网络断）→ 不算过期、不清登录，这次请求报 SessionUnavailableError
 * 判断只看刷新接口的结果种类，⛔ 不看报错文字。
 */
import type { components } from "@/types/api.gen";

export type SessionData = components["schemas"]["SessionData"];

export type RefreshResult = { kind: "ok"; session: SessionData } | { kind: "rejected" } | { kind: "failed"; /** 没人回答（网络断、后端正在重启）；false = 后端回了，只是这次换不了 */ unreachable: boolean };

/** 刷新暂时做不了：这次请求不发（发出去会被当成访客，拿到的不是这个人该看的） */
export class SessionUnavailableError extends Error {
  constructor(readonly unreachable: boolean) {
    super("session refresh unavailable");
    this.name = "SessionUnavailableError";
  }
}

export interface SessionTokenDeps {
  /** 调刷新接口（Cookie 由浏览器带上） */
  requestRefresh: () => Promise<RefreshResult>;
  now: () => number;
  /** 本地记着登录过（用户信息还在）：内存里没有令牌时才值得去换 */
  isLoggedIn: () => boolean;
  /** 换到了：更新显示的用户 */
  onRenewed: (session: SessionData) => void;
  /** 换不到：清掉本地登录态并提示 */
  onExpired: () => void;
  /** 跨标签页串行（同一浏览器几个标签页同时换时一个一个来）；没有时直接执行 */
  withLock?: <T>(run: () => Promise<T>) => Promise<T>;
}

/** 剩下不到这么多时就先换（留出请求在路上的时间） */
const RENEW_MARGIN_MS = 30_000;

export interface SessionToken {
  /** 登录或换到新令牌时记下：expiresIn 是秒，按收到的时刻自己计时 */
  set(accessToken: string, expiresIn: number): void;
  clear(): void;
  /** 发请求前取令牌：没登录为 null；快到期先换（与别的请求共用一次） */
  ensure(): Promise<string | null>;
  /** 不管还剩多久都换一次（请求被说成登录过期时、外部登录回来时） */
  renew(): Promise<string | null>;
}

export function createSessionToken(deps: SessionTokenDeps): SessionToken {
  let token: string | null = null;
  let deadline = 0;
  let inflight: Promise<string | null> | null = null;

  const set = (accessToken: string, expiresIn: number) => {
    token = accessToken;
    deadline = deps.now() + expiresIn * 1000;
  };
  const clear = () => {
    token = null;
    deadline = 0;
  };

  const renew = () => {
    if (inflight) return inflight;
    const lock = deps.withLock ?? ((run) => run());
    inflight = lock(() => deps.requestRefresh())
      .then((result) => {
        if (result.kind === "ok") {
          set(result.session.accessToken, result.session.expiresIn);
          deps.onRenewed(result.session);
          return token;
        }
        if (result.kind === "rejected") {
          clear();
          deps.onExpired();
          return null;
        }
        throw new SessionUnavailableError(result.unreachable);
      })
      .finally(() => {
        inflight = null;
      });
    return inflight;
  };

  const ensure = async () => {
    if (inflight) return inflight;
    if (token && deps.now() < deadline - RENEW_MARGIN_MS) return token;
    if (!token && !deps.isLoggedIn()) return null;
    return renew();
  };

  return { set, clear, ensure, renew };
}
