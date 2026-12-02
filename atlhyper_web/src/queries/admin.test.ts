import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const authApi = vi.hoisted(() => ({
  getPermissionTable: vi.fn(),
  getUserList: vi.fn(),
  getAuditLogs: vi.fn(),
  registerUser: vi.fn(),
  updateUserRole: vi.fn(),
  updateUserStatus: vi.fn(),
  deleteUser: vi.fn(),
}));
const commandsApi = vi.hoisted(() => ({ getCommandHistory: vi.fn() }));
vi.mock("@/api/auth", () => authApi);
vi.mock("@/api/commands", () => commandsApi);

import { deleteUserMutation, registerUserMutation, updateUserRoleMutation, updateUserStatusMutation, userListQuery } from "./admin";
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
    authApi.getUserList.mockResolvedValue({ data: { data: null } });
    expect(await new QueryClient().fetchQuery(userListQuery(true))).toEqual([]);
  });
});

describe("用户的写操作", () => {
  it.each([
    ["新增", () => registerUserMutation(), { username: "u", password: "p" }, "registerUser"],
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

  it("失败时不动用户列表", async () => {
    authApi.deleteUser.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    client.setQueryData(adminKeys.users(), []);

    await expect(runMutation(client, deleteUserMutation(), 2)).rejects.toThrow("forbidden");
    expect(client.getQueryState(adminKeys.users())?.isInvalidated).toBe(false);
  });
});

