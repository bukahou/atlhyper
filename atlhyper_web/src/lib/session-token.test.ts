import { describe, expect, it, vi } from "vitest";
import { createSessionToken, SessionUnavailableError, type RefreshResult, type SignInAgain } from "./session-token";

const user = { id: 7, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1 as const, kind: "local" as const };

function harness(opts: { loggedIn?: boolean; results?: RefreshResult[] } = {}) {
  let now = 1_000_000;
  let loggedIn = opts.loggedIn ?? true;
  const results = [...(opts.results ?? [])];
  let release: (() => void) | null = null;
  const requestRefresh = vi.fn(
    () =>
      new Promise<RefreshResult>((resolve) => {
        release = () => resolve(results.shift() ?? { kind: "rejected" });
      }),
  );
  const onRenewed = vi.fn();
  const onExpired = vi.fn<(again?: SignInAgain) => void>(() => {
    loggedIn = false;
  });
  const s = createSessionToken({ requestRefresh, now: () => now, isLoggedIn: () => loggedIn, onRenewed, onExpired });
  return {
    s,
    requestRefresh,
    onRenewed,
    onExpired,
    advance: (ms: number) => (now += ms),
    answer: async () => {
      await vi.waitFor(() => expect(release).not.toBeNull());
      const r = release!;
      release = null;
      r();
    },
  };
}

const ok = (accessToken: string, expiresIn = 900): RefreshResult => ({ kind: "ok", session: { accessToken, expiresIn, user } });

describe("访问令牌：只放内存，快到期就换", () => {
  it("没登录：不发刷新，不带令牌", async () => {
    const h = harness({ loggedIn: false });
    expect(await h.s.ensure()).toBeNull();
    expect(h.requestRefresh).not.toHaveBeenCalled();
  });

  it("令牌还新：直接用，不发刷新", async () => {
    const h = harness();
    h.s.set("a1", 900);
    h.advance(800_000);
    expect(await h.s.ensure()).toBe("a1");
    expect(h.requestRefresh).not.toHaveBeenCalled();
  });

  it("同一时刻只发一次刷新：几个请求一起等它，拿到同一张新令牌", async () => {
    const h = harness({ results: [ok("a2")] });
    h.s.set("a1", 900);
    h.advance(880_000); // 只剩 20 秒：不够用了
    const waiting = [h.s.ensure(), h.s.ensure(), h.s.ensure()];
    await h.answer();
    expect(await Promise.all(waiting)).toEqual(["a2", "a2", "a2"]);
    expect(h.requestRefresh).toHaveBeenCalledTimes(1);
    expect(h.onRenewed).toHaveBeenCalledTimes(1);
    expect(await h.s.ensure()).toBe("a2");
  });

  it("页面刚打开（内存里没有令牌、本地记着登录过）：先换一张再发请求", async () => {
    const h = harness({ results: [ok("a1")] });
    const first = h.s.ensure();
    await h.answer();
    expect(await first).toBe("a1");
  });

  it("该回那边确认一次了：说清用哪一家重新登录；别的原因结束的不带", async () => {
    const h = harness({ results: [{ kind: "rejected", signInAgain: { provider: "corp" } }] });
    const first = h.s.ensure();
    await h.answer();
    expect(await first).toBeNull();
    expect(h.onExpired.mock.calls).toEqual([[{ provider: "corp" }]]);
    const other = harness({ results: [{ kind: "rejected" }] });
    const second = other.s.ensure();
    await other.answer();
    await second;
    expect(other.onExpired.mock.calls).toEqual([[undefined]]);
  });

  it("换不到（登录已过期 / 退出 / 作废）：回到访客，只提示一次", async () => {
    const h = harness({ results: [{ kind: "rejected" }] });
    const waiting = [h.s.ensure(), h.s.ensure()];
    await h.answer();
    expect(await Promise.all(waiting)).toEqual([null, null]);
    expect(h.onExpired).toHaveBeenCalledTimes(1);
    expect(await h.s.ensure()).toBeNull(); // 已是访客：不再发刷新
    expect(h.requestRefresh).toHaveBeenCalledTimes(1);
  });

  it("暂时换不了（服务端出错、网络断）：不算过期、不清登录，这次请求报错", async () => {
    const h = harness({ results: [{ kind: "failed", unreachable: true }, ok("a2")] });
    const first = h.s.ensure();
    await h.answer();
    await expect(first).rejects.toBeInstanceOf(SessionUnavailableError);
    await expect(first).rejects.toMatchObject({ unreachable: true });
    expect(h.onExpired).not.toHaveBeenCalled();
    const second = h.s.ensure();
    await h.answer();
    expect(await second).toBe("a2");
  });

  it("请求被说成登录过期（session_expired）：强制换一次，换到了照常", async () => {
    const h = harness({ results: [ok("a2")] });
    h.s.set("a1", 900);
    const renewed = h.s.recover();
    await h.answer();
    expect(await renewed).toBe("a2");
  });

  it("请求被说成登录过期、而这时已经回到访客（发出之后退出了、改了密码）：不去换，也不再提示一遍", async () => {
    const h = harness({ loggedIn: false });
    expect(await h.s.recover()).toBeNull();
    expect(h.requestRefresh).not.toHaveBeenCalled();
    expect(h.onExpired).not.toHaveBeenCalled();
  });

  it("清掉之后不再带令牌", async () => {
    const h = harness({ loggedIn: false });
    h.s.set("a1", 900);
    h.s.clear();
    expect(await h.s.ensure()).toBeNull();
  });
});

describe("exchange：做一件会让现在的登录不再算数的事（确认是本人、改密码）", () => {
  const next = { accessToken: "b1", expiresIn: 900, user };

  it("换好之后用新的；换的时候别的请求等着，不带着旧的出去，也不去续期", async () => {
    const h = harness();
    h.s.set("a1", 900);
    let finish = () => {};
    const run = vi.fn(async (token: string) => {
      expect(token).toBe("a1");
      await new Promise<void>((resolve) => (finish = resolve));
      return { result: "done", session: next };
    });
    const exchanged = h.s.exchange(run);
    await vi.waitFor(() => expect(run).toHaveBeenCalled());
    const waiting = [h.s.ensure(), h.s.renew()];
    finish();
    expect(await exchanged).toBe("done");
    expect(await Promise.all(waiting)).toEqual(["b1", "b1"]);
    expect(h.requestRefresh).not.toHaveBeenCalled();
    expect(h.onRenewed).toHaveBeenCalledWith(next);
  });

  it("没有新的（改了密码）：登录就此结束，只提示一次；等着的请求按访客发，不带着旧的出去、不去续期", async () => {
    const h = harness();
    h.s.set("a1", 900);
    let finish = () => {};
    const run = vi.fn(async () => {
      await new Promise<void>((resolve) => (finish = resolve));
      return { result: "changed", session: null };
    });
    const exchanged = h.s.exchange(run);
    await vi.waitFor(() => expect(run).toHaveBeenCalled());
    const waiting = [h.s.ensure(), h.s.recover()];
    finish();
    expect(await exchanged).toBe("changed");
    expect(await Promise.all(waiting)).toEqual([null, null]);
    expect(await h.s.ensure()).toBeNull();
    expect(h.requestRefresh).not.toHaveBeenCalled();
    expect(h.onExpired).toHaveBeenCalledTimes(1);
  });

  it("没换成（如密码填错）：原来的登录不动，错误原样给出", async () => {
    const h = harness();
    h.s.set("a1", 900);
    await expect(h.s.exchange(() => Promise.reject(new Error("wrong")))).rejects.toThrow("wrong");
    expect(await h.s.ensure()).toBe("a1");
    expect(h.onExpired).not.toHaveBeenCalled();
  });

  it("换的时候拿着跨标签页的锁，别的标签页的续期排在后面；令牌快到期时先换好再去，不在拿着锁的时候续期（会等自己）", async () => {
    let held = false;
    const h = { results: [ok("a2")] };
    const s = createSessionToken({
      requestRefresh: async () => h.results.shift()!,
      now: () => 0,
      isLoggedIn: () => true,
      onRenewed: () => {},
      onExpired: () => {},
      withLock: async (work) => {
        expect(held).toBe(false);
        held = true;
        return work().finally(() => (held = false));
      },
    });
    s.set("a1", 1);
    const run = vi.fn(async () => {
      expect(held, "拿着锁").toBe(true);
      return { result: 1, session: next };
    });
    await s.exchange(run);
    expect(held).toBe(false);
    expect(run).toHaveBeenCalledWith("a2");
    expect(await s.ensure()).toBe("b1");
  });
});
