import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const authApi = vi.hoisted(() => ({
  getPermissionTable: vi.fn(),
  getUserList: vi.fn(),
  getAuditLogs: vi.fn(),
  registerUser: vi.fn(),
  issueSetupCode: vi.fn(),
  unlockUser: vi.fn(),
  updateUserRole: vi.fn(),
  updateUserStatus: vi.fn(),
  deleteUser: vi.fn(),
}));
const commandsApi = vi.hoisted(() => ({ getCommandHistory: vi.fn() }));
vi.mock("@/api/auth", () => authApi);
vi.mock("@/api/commands", () => commandsApi);

import { deleteUserMutation, issueSetupCodeMutation, registerUserMutation, unlockUserMutation, updateUserRoleMutation, updateUserStatusMutation, userListQuery } from "./admin";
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

describe("userListQuery / auditLogsQuery", () => {

  it("后端返回 null 时按空列表处理", async () => {
    authApi.getUserList.mockResolvedValue({ data: { data: null, onlyExternalAdmins: false } });
    expect(await new QueryClient().fetchQuery(userListQuery(true))).toEqual({ users: [], onlyExternalAdmins: false });
  });
});

describe("用户的写操作", () => {
  it.each([
    ["解锁", () => unlockUserMutation(), 2, "unlockUser"],
    ["改角色", () => updateUserRoleMutation(), { userId: 2, role: 1 }, "updateUserRole"],
    ["启停", () => updateUserStatusMutation(), { userId: 2, status: 0 }, "updateUserStatus"],
    ["删除", () => deleteUserMutation(), 2, "deleteUser"],
  ] as const)("%s：调用接口，成功后让用户列表重新取数", async (_label, factory, variables, apiName) => {
    authApi[apiName].mockResolvedValue({ data: { message: "ok" } });
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);

    await runMutation(client, factory() as MutationOptions<unknown, Error, unknown>, variables);

    expect(authApi[apiName]).toHaveBeenCalledWith(variables);
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
  });

  it("设定码只交给调用方：⛔ 不作为结果返回、不留在缓存里；列表重新取数", async () => {
    const code = { username: "u", code: "THE-SETUP-CODE", link: "/set-password#code=THE-SETUP-CODE", expiresAt: "", endedSessions: 0 };
    authApi.registerUser.mockResolvedValue({ data: { message: "ok", data: { userId: 5, setupCode: code } } });
    authApi.issueSetupCode.mockResolvedValue({ data: { message: "ok", data: code } });
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);
    const deliver = vi.fn();
    await runMutation(client, registerUserMutation(), { user: { username: "u", role: 1 }, deliver });
    expect(authApi.registerUser).toHaveBeenCalledWith({ username: "u", role: 1 });
    await runMutation(client, issueSetupCodeMutation(), { userId: 5, revokeNow: true, deliver });
    expect(authApi.issueSetupCode).toHaveBeenCalledWith({ userId: 5, revokeNow: true });
    expect(deliver.mock.calls).toEqual([[code], [code]]);
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
    expect(JSON.stringify(client.getMutationCache().getAll().map((m) => m.state.data))).not.toContain("THE-SETUP-CODE");
  });

  it("改等级、启停、删除没成也重新取列表：有一种没成是做到了一半（等级改了而设定码没作废，停用了而外部程序没断干净）", async () => {
    for (const run of [
      (client: QueryClient) => (authApi.updateUserRole.mockRejectedValue(new Error("half done")), runMutation(client, updateUserRoleMutation(), { userId: 2, role: 3 })),
      (client: QueryClient) => (authApi.updateUserStatus.mockRejectedValue(new Error("half done")), runMutation(client, updateUserStatusMutation(), { userId: 2, status: 0 })),
      (client: QueryClient) => (authApi.deleteUser.mockRejectedValue(new Error("half done")), runMutation(client, deleteUserMutation(), 2)),
    ]) {
      const client = new QueryClient();
      client.setQueryData(adminKeys.users(), []);
      await expect(run(client)).rejects.toThrow("half done");
      expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(true);
    }
  });

  it("别的失败不动用户列表", async () => {
    authApi.unlockUser.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);

    await expect(runMutation(client, unlockUserMutation(), 2)).rejects.toThrow("forbidden");
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(false);
  });
});

