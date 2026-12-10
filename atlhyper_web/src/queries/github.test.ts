import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升；api 层返回 axios 形状（{ data: { data } }）
const github = vi.hoisted(() => ({
  getConnection: vi.fn(),
  getRepos: vi.fn(),
  connect: vi.fn(),
  disconnect: vi.fn(),
  callback: vi.fn(),
  setRepoServices: vi.fn(),
}));
vi.mock("@/api/github", () => github);

import {
  completeGitHubInstallationMutation,
  connectGitHubMutation,
  disconnectGitHubMutation,
  githubConnectionQuery,
  githubReposQuery,
} from "./github";
import { githubKeys } from "./keys";

const connectionKey = githubKeys.connection();
const wrap = <T,>(data: T) => ({ data: { data } });

function invalidated(client: QueryClient, key: readonly unknown[]): boolean {
  return client.getQueryState(key)?.isInvalidated === true;
}

beforeEach(() => {
  for (const call of Object.values(github)) call.mockReset();
});

describe("启用条件", () => {
  it("没有权限时一律不发请求（页面此时整页显示演示数据）", () => {
    expect(githubConnectionQuery(false).enabled).toBe(false);
    expect(githubReposQuery(false, true).enabled).toBe(false);
  });

  it("仓库要先连接 GitHub", () => {
    expect(githubConnectionQuery(true).enabled).toBe(true);
    expect(githubReposQuery(true, false).enabled).toBe(false);
    expect(githubReposQuery(true, true).enabled).toBe(true);
  });
});

describe("键与信号", () => {
  it("键里没有数据源模式（新界面不读旧的模块演示开关）", () => {
    expect(githubConnectionQuery(true).queryKey).toEqual(["github", "connection"]);
    expect(githubReposQuery(true, true).queryKey).toEqual(["github", "repos"]);
  });

  it("解包后返回，并把取消信号交给 api 层", async () => {
    github.getConnection.mockResolvedValue(wrap({ configured: true, connected: true }));
    github.getRepos.mockResolvedValue(wrap(null));
    const client = new QueryClient();

    await expect(client.fetchQuery(githubConnectionQuery(true))).resolves.toEqual({ configured: true, connected: true });
    await expect(client.fetchQuery(githubReposQuery(true, true))).resolves.toEqual([]);

    expect(github.getConnection.mock.calls[0][0]).toBeInstanceOf(AbortSignal);
    expect(github.getRepos.mock.calls[0][0]).toBeInstanceOf(AbortSignal);
  });
});

describe("写操作", () => {
  it("发起连接：已经连上时让连接状态重新取数；需要跳转授权时不动缓存", async () => {
    const client = new QueryClient();
    client.setQueryData(connectionKey, { connected: false });

    github.connect.mockResolvedValue(wrap({ authUrl: "https://example.com/authorize" }));
    await client.getMutationCache().build(client, connectGitHubMutation()).execute();
    expect(invalidated(client, connectionKey)).toBe(false);

    github.connect.mockResolvedValue(wrap({ connected: true }));
    await client.getMutationCache().build(client, connectGitHubMutation()).execute();
    expect(invalidated(client, connectionKey)).toBe(true);
  });

  it("断开连接：无论成败都重新取连接状态", async () => {
    github.disconnect.mockRejectedValue(new Error("502"));
    const client = new QueryClient();
    client.setQueryData(connectionKey, { connected: true });

    await expect(client.getMutationCache().build(client, disconnectGitHubMutation()).execute()).rejects.toThrow("502");
    expect(invalidated(client, connectionKey)).toBe(true);
  });

  it("安装回跳：登记成功后让连接状态重新取数", async () => {
    github.callback.mockResolvedValue(wrap({ connected: true }));
    const client = new QueryClient();
    client.setQueryData(connectionKey, { connected: false });

    await client
      .getMutationCache()
      .build(client, completeGitHubInstallationMutation())
      .execute({ installationId: 42, setupAction: "install" });

    expect(github.callback).toHaveBeenCalledWith(42, "install");
    expect(invalidated(client, connectionKey)).toBe(true);
  });
});
