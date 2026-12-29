import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const authApi = vi.hoisted(() => ({
  getPermissionTable: vi.fn(),
  getUserList: vi.fn(),
  getAuditLogs: vi.fn(),
  addMembers: vi.fn(),
  changeMemberEmail: vi.fn(),
  issueSetupCode: vi.fn(),
  endUserLogins: vi.fn(),
  unlockUser: vi.fn(),
  updateUserRole: vi.fn(),
  updateUserStatus: vi.fn(),
  deleteUser: vi.fn(),
}));
const commandsApi = vi.hoisted(() => ({ getCommandHistory: vi.fn() }));
vi.mock("@/api/auth", () => authApi);
vi.mock("@/api/commands", () => commandsApi);

import {
  addMembersMutation, changeMemberEmailMutation, deleteUserMutation, endUserLoginsMutation, issueSetupCodeMutation, unlockUserMutation, updateUserRoleMutation, updateUserStatusMutation, userListQuery,
} from "./admin";
import { adminKeys } from "./keys";

function runMutation<TResult, TVariables>(
  client: QueryClient,
  options: MutationOptions<TResult, Error, TVariables>,
  variables: TVariables,
) {
  return client.getMutationCache().build(client, options).execute(variables);
}

beforeEach(() => {
  for (const call of [...Object.values(authApi), ...Object.values(commandsApi)]) call.mockReset();
});

describe("成员名单", () => {
  const limits = { onlyExternalAdmins: false, assignableRoles: [1, 2, 3], defaultRole: 1, maxPerAdd: 50 };

  it("后端返回 null 时按空列表处理；加成员时的可选等级与上限跟着名单一起来", async () => {
    authApi.getUserList.mockResolvedValue({ data: { message: "ok", data: null, ...limits } });
    expect(await new QueryClient().fetchQuery(userListQuery(true))).toEqual({ members: [], ...limits });
  });

  it("管不了成员的不问", () => {
    expect(userListQuery(false).enabled).toBe(false);
  });
});

describe("成员的写操作", () => {
  it.each([
    ["解锁", () => unlockUserMutation(), 2, "unlockUser"],
    ["改邮箱", () => changeMemberEmailMutation(), { userId: 2, email: "a@example.com" }, "changeMemberEmail"],
    ["改等级", () => updateUserRoleMutation(), { userId: 2, role: 1 }, "updateUserRole"],
    ["启停", () => updateUserStatusMutation(), { userId: 2, status: 0 }, "updateUserStatus"],
    ["删除", () => deleteUserMutation(), 2, "deleteUser"],
  ] as const)("%s：调用接口，成功后让名单重新取数", async (_label, factory, variables, apiName) => {
    authApi[apiName].mockResolvedValue({ data: { message: "ok" } });
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);

    await runMutation(client, factory() as MutationOptions<unknown, Error, unknown>, variables);

    expect(authApi[apiName]).toHaveBeenCalledWith(variables);
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
  });

  it("加成员：交回逐个的结果，名单重新取", async () => {
    const results = [{ email: "a@example.com", result: "added" }, { email: "zhao.example.com", result: "invalid" }];
    authApi.addMembers.mockResolvedValue({ data: { message: "ok", data: results } });
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);
    expect(await runMutation(client, addMembersMutation(), { emails: ["a@example.com", "zhao.example.com"], role: 1 })).toEqual(results);
    expect(authApi.addMembers).toHaveBeenCalledWith({ emails: ["a@example.com", "zhao.example.com"], role: 1 });
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
  });

  it("设密码的码只交给调用方：⛔ 不作为结果返回、不留在缓存里；名单重新取", async () => {
    const code = { username: "a@example.com", code: "THE-SETUP-CODE", link: "/set-password#code=THE-SETUP-CODE", expiresAt: "" };
    authApi.issueSetupCode.mockResolvedValue({ data: { message: "ok", data: code } });
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);
    const deliver = vi.fn();
    await runMutation(client, issueSetupCodeMutation(), { userId: 5, deliver });
    expect(authApi.issueSetupCode).toHaveBeenCalledWith(5);
    expect(deliver.mock.calls).toEqual([[code]]);
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
    expect(JSON.stringify(client.getMutationCache().getAll().map((m) => m.state.data))).not.toContain("THE-SETUP-CODE");
  });

  it("改等级、启停、改邮箱、退出登录、删除没成也重新取名单：有一种没成是做到了一半（等级改了而给过的码没作废，邮箱换了而外部程序没断干净）", async () => {
    for (const run of [
      (client: QueryClient) => (authApi.updateUserRole.mockRejectedValue(new Error("half done")), runMutation(client, updateUserRoleMutation(), { userId: 2, role: 3 })),
      (client: QueryClient) => (authApi.updateUserStatus.mockRejectedValue(new Error("half done")), runMutation(client, updateUserStatusMutation(), { userId: 2, status: 0 })),
      (client: QueryClient) => (authApi.changeMemberEmail.mockRejectedValue(new Error("half done")), runMutation(client, changeMemberEmailMutation(), { userId: 2, email: "a@example.com" })),
      (client: QueryClient) => (authApi.endUserLogins.mockRejectedValue(new Error("half done")), runMutation(client, endUserLoginsMutation(), 2)),
      (client: QueryClient) => (authApi.deleteUser.mockRejectedValue(new Error("half done")), runMutation(client, deleteUserMutation(), 2)),
    ]) {
      const client = new QueryClient();
      client.setQueryData(adminKeys.users(), []);
      await expect(run(client)).rejects.toThrow("half done");
      expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
    }
  });

  it("别的失败不动名单", async () => {
    authApi.unlockUser.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);

    await expect(runMutation(client, unlockUserMutation(), 2)).rejects.toThrow("forbidden");
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(false);
  });
});

