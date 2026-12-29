/**
 * 网页登录的访问令牌：只放在内存里（⛔ 不存 localStorage），快到期就用刷新接口换一张新的。
 *
 * 刷新令牌在 HttpOnly Cookie 里，脚本读不到也不必读：换令牌时浏览器自动带上。
 * - 同一时刻只发一次刷新，其余请求等它（几个请求一起到期时不会各换一次）
 * - 换不到（rejected：登录已过期、退出、作废）→ 回到访客，onExpired 只调一次
 * - 暂时换不了（failed：服务端出错、网络断）→ 不算过期、不清登录，这次请求报 SessionUnavailableError
 * 判断只看刷新接口的结果种类，⛔ 不看报错文字。
 *
 * 会让现在的登录不再算数的两件事（确认是本人：换成新的一条；改密码：全部作废）走 exchange，和续期排同一个队：几个标签页共用一份 Cookie，
 * 做的时候别的标签页不许正带着旧的那张去续期 —— 那张这时已经不算数，会把刚换上的登录当成失效清掉。
 */
import type { components } from "@/types/api.gen";

export type SessionData = components["schemas"]["SessionData"];

/** 用外部账号登录的，该回那边确认一次了：用哪一家重新登录（空 = 那一家已经不在了，或说不准） */
export type SignInAgain = NonNullable<components["schemas"]["SessionEndedFailure"]["signInAgain"]>;

export type RefreshResult = { kind: "ok"; session: SessionData } | { kind: "rejected"; signInAgain?: SignInAgain } | { kind: "failed"; /** 没人回答（网络断、后端正在重启）；false = 后端回了，只是这次换不了 */ unreachable: boolean };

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
  /** 换不到，或登录就此结束：清掉本地登录态并提示；signInAgain = 因为该回外部登录那边确认了 */
  onExpired: (signInAgain?: SignInAgain) => void;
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
  /** 不管还剩多久都换一次（外部登录回来时本地还没记着谁，也换） */
  renew(): Promise<string | null>;
  /** 请求被说成登录过期时换一次。发出之后这边已经回到访客的不换：换不到，还会多说一遍登录过期 */
  recover(): Promise<string | null>;
  /**
   * 拿现在的访问令牌去做一件会让这条登录不再算数的事。做的时候本页别的请求等着、别的标签页的续期排在后面。
   * run 没成时原来的登录不动，错误原样抛出；session 是换来的新登录，null = 登录就此结束（同换不到新令牌，走 onExpired）
   */
  exchange<T>(run: (accessToken: string) => Promise<{ result: T; session: SessionData | null }>): Promise<T>;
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
          deps.onExpired(result.signInAgain);
          return null;
        }
        throw new SessionUnavailableError(result.unreachable);
      })
      .finally(() => {
        inflight = null;
      });
    return inflight;
  };

  const recover = () => (inflight || deps.isLoggedIn() ? renew() : Promise.resolve(null));

  const ensure = async () => {
    if (inflight) return inflight;
    if (token && deps.now() < deadline - RENEW_MARGIN_MS) return token;
    if (!token && !deps.isLoggedIn()) return null;
    return renew();
  };

  const exchange: SessionToken["exchange"] = async (run) => {
    const current = await ensure(); // 先换好一张还能用一会儿的：拿着锁的时候不能再去续期（会等自己）
    if (!current) throw new SessionUnavailableError(false);
    const lock = deps.withLock ?? ((work) => work());
    const exchanging = lock(() => run(current)).then(({ result, session }) => {
      if (session) {
        set(session.accessToken, session.expiresIn);
        deps.onRenewed(session);
      } else {
        clear();
        deps.onExpired();
      }
      return result;
    });
    const settled = exchanging.then(
      () => token,
      () => token,
    );
    inflight = settled;
    void settled.finally(() => {
      if (inflight === settled) inflight = null;
    });
    return exchanging;
  };

  return { set, clear, ensure, renew, recover, exchange };
}
