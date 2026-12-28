import { describe, expect, it, vi } from "vitest";
import { createSessionToken, SessionUnavailableError, type RefreshResult } from "./session-token";

const user = { id: 7, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1 as const };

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
  const onExpired = vi.fn(() => {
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
    const renewed = h.s.renew();
    await h.answer();
    expect(await renewed).toBe("a2");
  });

  it("清掉之后不再带令牌", async () => {
    const h = harness({ loggedIn: false });
    h.s.set("a1", 900);
    h.s.clear();
    expect(await h.s.ensure()).toBeNull();
  });
});
