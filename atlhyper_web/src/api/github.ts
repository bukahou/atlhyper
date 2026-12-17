/**
 * GitHub 集成 API
 *
 * 功能一：连接管理
 * 功能二：仓库查看
 */

import type { components } from "@/types/api.gen";
import { get, post, put, del } from "./request";

type Schemas = components["schemas"];

/** 已授权的仓库：对应的服务与默认分支最近一次提交（取不到时 lastCommitStatus=unavailable） */
export type GitHubRepo = Schemas["GitHubRepo"];
export type GitHubCommit = Schemas["GitHubCommit"];
export type RepoServiceRef = Schemas["RepoServiceRef"];
export type ServiceTargetOption = Schemas["ServiceTargetOption"];

// ============================================================
// 响应类型
// ============================================================

/** GitHub App 的连接状态；configured=false 时部署没给 App 凭据，其余 GitHub 接口都不存在 */
export type GitHubConnection = Schemas["GitHubConnection"];

type ConnectionResponse = Schemas["GitHubConnectionResponse"];

/** 发起连接 / 安装回跳的结果：已连上时带账号；还没装 App 时 connected=false 并给 authUrl */
type ConnectResponse = Schemas["GitHubConnectResponse"];

type ReposResponse = Schemas["GitHubRepoListResponse"];

// ============================================================
// API 方法
// ============================================================

/**
 * 获取 GitHub 连接状态
 * GET /api/github/connection
 */
export function getConnection(signal?: AbortSignal) {
  return get<ConnectionResponse>("/api/github/connection", undefined, signal);
}

/**
 * 发起 OAuth 连接
 * POST /api/github/connect
 */
export function connect() {
  return post<ConnectResponse>("/api/github/connect");
}

/**
 * GitHub App 安装回调
 * POST /api/github/callback
 */
export function callback(installationId: number, setupAction: string) {
  return post<ConnectResponse>("/api/github/callback", {
    installationId,
    setupAction,
  } satisfies Schemas["GitHubInstallCallback"]);
}

/**
 * 断开连接
 * DELETE /api/github/disconnect
 */
export function disconnect() {
  return del<Schemas["MessageResponse"]>("/api/github/disconnect");
}

/**
 * 获取已授权仓库列表
 * GET /api/github/repos
 */
export function getRepos(signal?: AbortSignal) {
  return get<ReposResponse>("/api/github/repos", undefined, signal);
}

/**
 * 把一个仓库对应的服务整组换掉（空数组 = 清掉）
 * PUT /api/github/repos/{owner}/{repo}/services
 */
export function setRepoServices(fullName: string, services: RepoServiceRef[]) {
  const [owner, repo] = fullName.split("/");
  return put<{ message: string }>(`/api/github/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/services`, { services });
}

/**
 * 登记服务时的选项：这个集群链路里的服务，有两个以上环境的带环境选项（只有一个环境时为空数组）
 * GET /api/github/service-options
 */
export function getServiceOptions(clusterId: string, signal?: AbortSignal) {
  return get<Schemas["GitHubServiceOptionsResponse"]>("/api/github/service-options", { cluster_id: clusterId }, signal);
}
