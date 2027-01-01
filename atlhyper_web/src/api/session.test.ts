import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import axios from "axios";
import type { SessionData } from "@/lib/login/session-token";
import { connectSession, exchangeSession, onSessionExpired, postAs, requestSessionRefresh, session } from "./session";

const user = { id: 7, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1 as const, kind: "local" as const };
const fresh = (accessToken: string) => ({ accessToken, expiresIn: 900, user });
const answer = (status: number, body: object) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

const fetchMock = vi.fn<() => Promise<Response>>();

beforeEach(() => {
  vi.useFakeTimers();
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("续期碰上登录刚换成新的一条（别的标签页确认了身份）", () => {
  it("稍等再试：新的 Cookie 到了就续得上，不把刚换上的登录当成失效", async () => {
    fetchMock.mockResolvedValueOnce(answer(409, { error: "x", code: "session_replaced" })).mockResolvedValueOnce(answer(200, { message: "ok", data: fresh("a2") }));
    const result = requestSessionRefresh();
    await vi.runAllTimersAsync();
    expect(await result).toMatchObject({ kind: "ok", session: { accessToken: "a2" } });
  });

  it("一直没有新的（那一次的回答丢了）：当成失效，去重新登录，不会一直卡着", async () => {
    fetchMock.mockImplementation(async () => answer(409, { error: "x", code: "session_replaced" }));
    const result = requestSessionRefresh();
    await vi.runAllTimersAsync();
    expect(await result).toEqual({ kind: "rejected" });
    expect(fetchMock).toHaveBeenCalledTimes(4);
  });
});

describe("续期被拒", () => {
  it("该回那边确认一次了：带着用哪一家重新登录，那一家不在了时为空；普通的过期不带", async () => {
    for (const again of [{ provider: "corp" }, { provider: "" }, undefined]) {
      fetchMock.mockResolvedValueOnce(answer(401, { error: "x", code: "session_expired", ...(again && { signInAgain: again }) }));
      expect(await requestSessionRefresh()).toEqual({ kind: "rejected", signInAgain: again });
    }
  });
});

describe("做一件会让现在的登录不再算数的事", () => {
  beforeEach(() => {
    connectSession({ isLoggedIn: () => true, onRenewed: () => {}, onExpired: () => {} });
    session.set("a1", 900);
  });
  const exchange = (path: string, body: object) => exchangeSession((token) => postAs<{ data: SessionData | null }>(path, body, token), (answer) => answer.data);
  const failure = (status: number, code: string) => Object.assign(new Error(code), { isAxiosError: true, response: { status, data: { code } } });

  it("带着访问令牌、等 30 秒；换好之后用新的", async () => {
    const post = vi.spyOn(axios, "post").mockResolvedValue({ data: { message: "ok", data: fresh("b1") } });
    expect(await exchange("/api/v2/auth/session/confirm", { password: "x" })).toMatchObject({ message: "ok" });
    expect(post.mock.calls[0][0]).toMatch(/\/api\/v2\/auth\/session\/confirm$/);
    expect(post.mock.calls[0][2]).toMatchObject({ timeout: 30_000, headers: { Authorization: "Bearer a1" } });
    expect(await session.ensure()).toBe("b1");
  });

  it("密码不对（403）：不续期、不掉线，错误原样给出", async () => {
    vi.spyOn(axios, "post").mockRejectedValue(failure(403, "bad_credentials"));
    await expect(exchange("/x", {})).rejects.toThrow("bad_credentials");
    expect(fetchMock).not.toHaveBeenCalled();
    expect(await session.ensure()).toBe("a1");
  });

  it("令牌其实已经失效：换一次令牌再试一次", async () => {
    fetchMock.mockResolvedValue(answer(200, { message: "ok", data: fresh("a2") }));
    const post = vi.spyOn(axios, "post").mockRejectedValueOnce(failure(401, "session_expired")).mockResolvedValueOnce({ data: { message: "ok", data: fresh("b1") } });
    await exchange("/x", {});
    expect(post.mock.calls.map((c) => (c[2]?.headers as { Authorization: string }).Authorization)).toEqual(["Bearer a1", "Bearer a2"]);
  });

  it("改了密码、没有新的登录：先回到访客再把结果交出来，通知登录结束了一次", async () => {
    const steps: string[] = [];
    connectSession({ isLoggedIn: () => !steps.includes("回到访客"), onRenewed: () => {}, onExpired: () => steps.push("回到访客") });
    const off = onSessionExpired(() => steps.push("通知"));
    vi.spyOn(axios, "post").mockResolvedValue({ data: { message: "ok", data: null } });
    await exchange("/x", {}).then(() => steps.push("交出结果"));
    off();
    expect(steps).toEqual(["回到访客", "通知", "交出结果"]);
    expect(await session.ensure()).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
