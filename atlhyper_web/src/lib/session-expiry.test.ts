import { describe, expect, it, vi } from "vitest";
import { watchSessionExpiry } from "./session-expiry";

function harness(loggedIn: boolean, stillValid: boolean) {
  let listener: ((e: { type: string }) => void) | null = null;
  let state = loggedIn;
  const onExpired = vi.fn();
  const refresh = vi.fn(async () => {
    if (!stillValid) state = false;
  });
  const stop = watchSessionExpiry({
    subscribe: (l) => {
      listener = l;
      return () => (listener = null);
    },
    isLoggedIn: () => state,
    refresh,
    onExpired,
  });
  return { fire: (type = "unauthorized") => listener?.({ type }), refresh, onExpired, stop, has: () => listener !== null };
}

describe("watchSessionExpiry", () => {
  it("登录过期：收到 401 后重取一次身份，后端不认了才提示一次", async () => {
    const h = harness(true, false);
    h.fire();
    h.fire(); // 同时几个请求都 401：只重取一次
    await vi.waitFor(() => expect(h.onExpired).toHaveBeenCalledTimes(1));
    expect(h.refresh).toHaveBeenCalledTimes(1);
    h.fire(); // 已经是访客：不再提示
    await Promise.resolve();
    expect(h.onExpired).toHaveBeenCalledTimes(1);
  });

  it("身份仍有效（只是这项没权限）不提示；访客的 401 与 403 不理", async () => {
    const valid = harness(true, true);
    valid.fire();
    await vi.waitFor(() => expect(valid.refresh).toHaveBeenCalled());
    expect(valid.onExpired).not.toHaveBeenCalled();

    const guest = harness(false, false);
    guest.fire();
    guest.fire("forbidden");
    expect(guest.refresh).not.toHaveBeenCalled();
  });

  it("停止后不再监听", () => {
    const h = harness(true, false);
    h.stop();
    expect(h.has()).toBe(false);
  });
});
