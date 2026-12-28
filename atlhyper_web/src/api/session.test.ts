import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import axios from "axios";
import type { SessionData } from "@/lib/session-token";
import { connectSession, exchangeSession, postAs, requestSessionRefresh, session } from "./session";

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

describe("续期碰上登录刚换成新的一条（别的标签页改了密码、确认了身份）", () => {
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

describe("拿现在的登录换一条新的", () => {
  beforeEach(() => {
    connectSession({ isLoggedIn: () => true, onRenewed: () => {}, onExpired: () => {} });
    session.set("a1", 900);
  });
  const exchange = (path: string, body: object) => exchangeSession((token) => postAs<{ data: SessionData | null }>(path, body, token));
  const failure = (status: number, code: string) => Object.assign(new Error(code), { isAxiosError: true, response: { status, data: { code } } });

  it("带着访问令牌、等 30 秒；换好之后用新的", async () => {
    const post = vi.spyOn(axios, "post").mockResolvedValue({ data: { message: "ok", data: fresh("b1"), endedSessions: 1 } });
    expect(await exchange("/api/v2/auth/account/password", { currentPassword: "x" })).toMatchObject({ endedSessions: 1 });
    expect(post.mock.calls[0][0]).toMatch(/\/api\/v2\/auth\/account\/password$/);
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

  it("密码换好了、这台没换上新的登录：不报错，由页面说要重新登录", async () => {
    vi.spyOn(axios, "post").mockResolvedValue({ data: { message: "ok", data: null, endedSessions: 0 } });
    expect(await exchange("/x", {})).toMatchObject({ data: null });
  });
});
