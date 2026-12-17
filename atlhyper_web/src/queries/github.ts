/**
 * GitHub 连接的取数与写操作描述（设置 → GitHub 页）
 *
 * 读需要权限（github.manage）：有没有权限由调用方用 useCan 得到后传进来；
 * 没有权限时页面整页显示演示数据（由页面自己取，不经过这里）。
 * 直接调 api/ 并解包；读函数把取消信号原样交给 api 层。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import * as api from "@/api/github";
import type { RepoServiceRef } from "@/api/github";
import { githubKeys } from "./keys";
import { REFRESH } from "./refresh";

/** GitHub App 的连接状态 */
export function githubConnectionQuery(canManageGitHub: boolean) {
  return queryOptions({
    queryKey: githubKeys.connection(),
    queryFn: async ({ signal }) => (await api.getConnection(signal)).data.data,
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: canManageGitHub,
  });
}

/** 已授权的仓库。connected 为假（还没连接 GitHub）时不取 */
export function githubReposQuery(canManageGitHub: boolean, connected: boolean) {
  return queryOptions({
    queryKey: githubKeys.repos(),
    queryFn: async ({ signal }) => (await api.getRepos(signal)).data.data ?? [],
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: canManageGitHub && connected,
  });
}

/** 登记服务时的选项（有两个以上环境的服务带环境选项）：编辑对话框打开时取 */
export function githubServiceOptionsQuery(clusterId: string, enabled: boolean) {
  return queryOptions({
    queryKey: githubKeys.serviceOptions(clusterId),
    queryFn: async ({ signal }) => (await api.getServiceOptions(clusterId, signal)).data.data,
    staleTime: REFRESH.standard,
    enabled: enabled && clusterId !== "",
  });
}

/** 发起连接。已经装过 App 时后端直接返回 connected：让连接状态重新取数；否则由调用方跳转到授权地址 */
export function connectGitHubMutation() {
  return mutationOptions({
    mutationFn: async () => (await api.connect()).data.data,
    onSuccess: (connectResult, _variables, _onMutateResult, context) => {
      if (connectResult?.connected) void context.client.invalidateQueries({ queryKey: githubKeys.all });
    },
  });
}

/** 断开连接。无论成败都重新取连接状态：界面显示后端的真实状态 */
export function disconnectGitHubMutation() {
  return mutationOptions({
    mutationFn: async () => {
      await api.disconnect();
    },
    onSettled: (_result, _error, _variables, _onMutateResult, context) =>
      context.client.invalidateQueries({ queryKey: githubKeys.all }),
  });
}

export interface GitHubInstallation {
  installationId: number;
  setupAction: string;
}

/** GitHub App 安装完成后的回跳：把 installation 交给后端登记 */
export function completeGitHubInstallationMutation() {
  return mutationOptions({
    mutationFn: async ({ installationId, setupAction }: GitHubInstallation) =>
      (await api.callback(installationId, setupAction)).data.data,
    onSuccess: (_connection, _installation, _onMutateResult, context) => {
      void context.client.invalidateQueries({ queryKey: githubKeys.all });
    },
  });
}

/** 把一个仓库对应的服务整组换掉；成功后重取仓库列表 */
export function setRepoServicesMutation() {
  return mutationOptions({
    mutationFn: async ({ fullName, services }: { fullName: string; services: RepoServiceRef[] }) => {
      await api.setRepoServices(fullName, services);
    },
    onSuccess: (_result, _change, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: githubKeys.all }),
  });
}
