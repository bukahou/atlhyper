import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const authApi = vi.hoisted(() => ({
  getAuthProviders: vi.fn(), login: vi.fn(), externalLoginURL: vi.fn(), startPassword: vi.fn(), finishPassword: vi.fn(), finishOwnEmail: vi.fn(), renameOwnAccount: vi.fn(), getMe: vi.fn(),
}));
const clusterApi = vi.hoisted(() => ({ getClusterList: vi.fn() }));
vi.mock("@/api/auth", () => authApi);
vi.mock("@/api/cluster", () => clusterApi);

import { authProvidersQuery, finishOwnEmailMutation, finishPasswordMutation, loginMutation, renameOwnAccountMutation, startPasswordMutation } from "./session";

beforeEach(() => {
  for (const call of Object.values(authApi)) call.mockReset();
});

describe("authProvidersQuery", () => {
  it("都能用时不轮询；有暂时连不上的就隔一会儿再问，恢复后按钮自己能点", () => {
    const interval = authProvidersQuery().refetchInterval as (query: unknown) => number | false;
    const withData = (data: unknown) => interval({ state: { data } });
    expect(withData(undefined)).toBe(false);
    expect(withData([])).toBe(false);
    expect(withData([{ id: "google", displayName: "Google", available: true }])).toBe(false);
    expect(withData([{ id: "google", displayName: "Google", available: false }])).toBe(10_000);
  });

  it("返回解包后的列表，带取消信号", async () => {
    authApi.getAuthProviders.mockResolvedValue({ data: { data: [{ id: "google", displayName: "Google", available: true }] } });

    expect(await new QueryClient().fetchQuery(authProvidersQuery())).toEqual([{ id: "google", displayName: "Google", available: true }]);
    expect(authApi.getAuthProviders.mock.calls[0][0]).toBeInstanceOf(AbortSignal);
  });
});

describe("loginMutation", () => {
  it("把用户名密码交给接口，返回解包后的登录结果", async () => {
    const loginData = { token: "demo-token", user: { id: 1 }, cluster_ids: [] };
    authApi.login.mockResolvedValue({ data: { data: loginData } });
    const client = new QueryClient();

    const result = await client
      .getMutationCache()
      .build(client, loginMutation())
      .execute({ username: "u", password: "p" });

    expect(authApi.login).toHaveBeenCalledWith({ username: "u", password: "p" });
    expect(result).toBe(loginData);
  });
});

describe("凭验证码设密码", () => {
  it("第一步交回隔几秒能再寄、码管几分钟", async () => {
    authApi.startPassword.mockResolvedValue({ data: { message: "ok", data: { resendAfterSeconds: 60, codeMinutes: 10 } } });
    const client = new QueryClient();
    expect(await client.getMutationCache().build(client, startPasswordMutation()).execute({ email: "a@example.com", language: "ja" })).toEqual({ resendAfterSeconds: 60, codeMinutes: 10 });
    expect(authApi.startPassword).toHaveBeenCalledWith({ email: "a@example.com", language: "ja" });
  });

  it("第二步交回新的登录与没退干净的；验证码、新密码用完不留在缓存里", async () => {
    authApi.finishPassword.mockResolvedValue({ data: { message: "ok", data: null, sessionsKept: true, programsKept: false } });
    const client = new QueryClient();
    const request = { email: "a@example.com", code: "482913", newPassword: "a brand new password" };
    expect(await client.getMutationCache().build(client, finishPasswordMutation()).execute(request)).toEqual({ session: null, sessionsKept: true, programsKept: false });
    await new Promise((resolve) => setTimeout(resolve, 5));
    expect(client.getMutationCache().getAll()).toEqual([]);
  });
});

it("改了名字、补了邮箱：重读是谁、还能改哪几样", async () => {
  const client = new QueryClient();
  for (const api of [authApi.renameOwnAccount, authApi.finishOwnEmail]) api.mockResolvedValue({ data: { message: "ok" } });
  authApi.getMe.mockResolvedValue({ data: { data: { user: null, account: null, level: 0, permissions: [] } } });
  await client.getMutationCache().build(client, renameOwnAccountMutation()).execute("Alice");
  expect(authApi.getMe).toHaveBeenCalledTimes(1);
  await client.getMutationCache().build(client, finishOwnEmailMutation()).execute({ email: "a@example.com", code: "482913" });
  expect(authApi.getMe).toHaveBeenCalledTimes(2);
});
