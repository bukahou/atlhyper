import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const api = vi.hoisted(() => ({
  listProviders: vi.fn(),
  getBudgets: vi.fn(),
  createProvider: vi.fn(),
  updateProvider: vi.fn(),
  deleteProvider: vi.fn(),
  createKey: vi.fn(),
  updateKey: vi.fn(),
  deleteKey: vi.fn(),
  updateProviderRoles: vi.fn(),
  updateBudget: vi.fn(),
}));
vi.mock("@/api/ai-provider", () => api);

import type { AIProvider } from "@/api/ai-provider";
import { aiProvidersQuery, assignAIRoleMutation, createAIProviderMutation, deleteAIKeyMutation, deleteAIProviderMutation, saveAIKeyMutation, updateAIBudgetMutation, updateAIProviderMutation } from "./ai-settings";
import { aiChatKeys, aiSettingsKeys } from "./keys";

const assignmentKeys = [aiSettingsKeys.providers(), aiSettingsKeys.roles(), aiChatKeys.conversations()];

function clientWithCache(): QueryClient {
  const client = new QueryClient();
  for (const key of [...assignmentKeys, aiSettingsKeys.budgets()]) client.setQueryData(key, { cached: true });
  return client;
}

function invalidated(client: QueryClient, key: readonly unknown[]): boolean {
  return client.getQueryState(key)?.isInvalidated === true;
}

function runMutation<TResult, TVariables>(
  client: QueryClient,
  options: MutationOptions<TResult, Error, TVariables>,
  variables: TVariables,
) {
  return client.getMutationCache().build(client, options).execute(variables);
}

beforeEach(() => {
  for (const call of Object.values(api)) {
    call.mockReset();
    call.mockResolvedValue({ data: {} });
  }
});

describe("读：Provider / 角色 / 预算", () => {

  it("Provider 列表全页共用一个键：多处使用只请求一次", async () => {
    api.listProviders.mockResolvedValue({ data: { providers: [], settings: { chatReady: true }, models: [] } });
    const client = new QueryClient();

    const [first, second] = await Promise.all([
      client.fetchQuery(aiProvidersQuery(true)),
      client.fetchQuery(aiProvidersQuery(true)),
    ]);

    expect(first).toBe(second);
    expect(api.listProviders).toHaveBeenCalledTimes(1);
    expect(api.listProviders.mock.calls[0][0]).toBeInstanceOf(AbortSignal);
  });
});


describe("写：Provider 与全局设置", () => {
  it.each([
    ["新增", () => createAIProviderMutation(), { key: { keyId: 7 }, model: { name: "p", model: "m" } }],
    ["修改", () => updateAIProviderMutation(), { providerId: 3, key: { keyId: 7 }, changes: { name: "p2" } }],
    ["存密钥", () => saveAIKeyMutation(), { id: 7, body: { provider: "openai", baseUrl: "" } }],
    ["删密钥", () => deleteAIKeyMutation(), 7],
    ["删除", () => deleteAIProviderMutation(), 3],
  ] as const)("%s成功后，Provider 列表、角色总览、对话可用性都重新取数", async (_label, factory, variables) => {
    const client = clientWithCache();

    await runMutation(client, factory() as MutationOptions<unknown, Error, unknown>, variables);

    expect(assignmentKeys.map((key) => invalidated(client, key))).toEqual([true, true, true]);
    expect(invalidated(client, aiSettingsKeys.budgets())).toBe(false);
  });

  it("修改 Provider 时把 ID 与改动分开交给接口", async () => {
    await runMutation(clientWithCache(), updateAIProviderMutation(), { providerId: 3, key: { keyId: 7 }, changes: { name: "p2" } });
    expect(api.updateProvider).toHaveBeenCalledWith(3, { name: "p2", keyId: 7 });
  });

  it("接入模型时填的是新密钥：先存密钥，模型用它；模型没存成就把刚存的那把删掉", async () => {
    const newKey = { provider: "openai", apiKey: "k" } as const;
    api.createKey.mockResolvedValue({ data: { id: 9 } });
    await runMutation(clientWithCache(), createAIProviderMutation(), { key: { newKey }, model: { name: "p", model: "m" } });
    expect(api.createKey).toHaveBeenCalledWith(newKey);
    expect(api.createProvider).toHaveBeenCalledWith({ name: "p", model: "m", keyId: 9 });
    expect(api.deleteKey).not.toHaveBeenCalled();

    api.createProvider.mockRejectedValue(new Error("refused"));
    await expect(runMutation(clientWithCache(), createAIProviderMutation(), { key: { newKey }, model: { name: "p", model: "m" } })).rejects.toThrow("refused");
    expect(api.deleteKey).toHaveBeenCalledWith(9);
  });

  it("失败时不动缓存", async () => {
    api.deleteProvider.mockRejectedValue(new Error("in use"));
    const client = clientWithCache();

    await expect(runMutation(client, deleteAIProviderMutation(), 3)).rejects.toThrow("in use");
    expect(assignmentKeys.map((key) => invalidated(client, key))).toEqual([false, false, false]);
  });
});

describe("assignAIRoleMutation", () => {
  const providers = [
    { id: 1, roles: ["chat", "background"] },
    { id: 2, roles: [] },
  ] as unknown as AIProvider[];

  it("先从现在的持有者身上拿掉角色，再加到新的 Provider 上", async () => {
    await runMutation(clientWithCache(), assignAIRoleMutation(), { role: "chat", providerId: 2, providers });

    expect(api.updateProviderRoles.mock.calls).toEqual([
      [1, ["background"]],
      [2, ["chat"]],
    ]);
  });

  it("取消分配：只从持有者身上拿掉", async () => {
    await runMutation(clientWithCache(), assignAIRoleMutation(), { role: "chat", providerId: null, providers });
    expect(api.updateProviderRoles.mock.calls).toEqual([[1, ["background"]]]);
  });

  it("无论成败都重新取数：第二步失败时界面要如实显示该角色没人持有", async () => {
    api.updateProviderRoles.mockResolvedValueOnce({ data: {} }).mockRejectedValueOnce(new Error("conflict"));
    const client = clientWithCache();

    await expect(
      runMutation(client, assignAIRoleMutation(), { role: "chat", providerId: 2, providers }),
    ).rejects.toThrow("conflict");
    expect(assignmentKeys.map((key) => invalidated(client, key))).toEqual([true, true, true]);
  });
});

describe("updateAIBudgetMutation", () => {
  it("把角色与改动分开交给接口，成功后只让预算重新取数", async () => {
    const client = clientWithCache();

    await runMutation(client, updateAIBudgetMutation(), { role: "chat", changes: { dailyCallLimit: 100 } });

    expect(api.updateBudget).toHaveBeenCalledWith("chat", { dailyCallLimit: 100 });
    expect(invalidated(client, aiSettingsKeys.budgets())).toBe(true);
    expect(invalidated(client, aiSettingsKeys.providers())).toBe(false);
  });
});
