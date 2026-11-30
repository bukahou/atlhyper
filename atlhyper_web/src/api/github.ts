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

// ============================================================
// 响应类型
// ============================================================

/** GitHub App 的连接状态 */
export interface GitHubConnection {
  /** 部署时给了 GitHub App 凭据；没给时其余 GitHub 接口都不存在 */
  configured: boolean;
  connected: boolean;
  accountLogin: string;
  avatarUrl: string;
  installationId: number;
}

interface ConnectionResponse {
  message: string;
  data: GitHubConnection;
}

interface ConnectResponse {
  data: {
    authUrl?: string;
    connected?: boolean;
    accountLogin?: string;
    avatarUrl?: string;
    installationId?: number;
  };
}

interface CallbackResponse {
  data: {
    connected: boolean;
    accountLogin: string;
    avatarUrl: string;
    installationId: number;
  };
}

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
  return post<CallbackResponse>("/api/github/callback", {
    installation_id: installationId,
    setup_action: setupAction,
  });
}

/**
 * 断开连接
 * DELETE /api/github/disconnect
 */
export function disconnect() {
  return del<{ message: string }>("/api/github/disconnect");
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
