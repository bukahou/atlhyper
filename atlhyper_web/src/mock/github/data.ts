/**
 * GitHub 集成 Mock 数据
 */
import type { GitHubRepo } from "@/api/github";

export interface MockGitHubConnection {
  /** 部署时给了 GitHub App 凭据；没给时连不上 */
  configured: boolean;
  connected: boolean;
  accountLogin: string;
  avatarUrl: string;
  installationId: number;
}

export const MOCK_GITHUB_CONNECTION: MockGitHubConnection = {
  configured: true,
  connected: true,
  accountLogin: "example-org",
  avatarUrl: "",
  installationId: 12345678,
};

export const MOCK_GITHUB_NOT_CONNECTED: MockGitHubConnection = {
  configured: true,
  connected: false,
  accountLogin: "",
  avatarUrl: "",
  installationId: 0,
};

export type MockAuthorizedRepo = GitHubRepo;

const hoursAgo = (h: number) => new Date(Date.now() - h * 3600_000).toISOString();

export const MOCK_AUTHORIZED_REPOS: MockAuthorizedRepo[] = [
  {
    fullName: "example-org/demo-app", defaultBranch: "main", private: false, mappingEnabled: true,
    services: [{ namespace: "shop", name: "checkout" }, { namespace: "shop", name: "catalog" }],
    lastCommit: { sha: "0000000000000000000000000000000000000001", message: "修复购物车数量上限", author: "dev-a", avatarUrl: "", date: hoursAgo(5) },
    lastCommitStatus: "ok",
  },
  {
    fullName: "example-org/cluster-config", defaultBranch: "main", private: true, mappingEnabled: true,
    services: [],
    lastCommit: { sha: "0000000000000000000000000000000000000002", message: "checkout 升到新版本", author: "dev-b", avatarUrl: "", date: hoursAgo(4) },
    lastCommitStatus: "ok",
  },
  {
    fullName: "example-org/atlhyper", defaultBranch: "main", private: false, mappingEnabled: false,
    services: [], lastCommitStatus: "unavailable",
  },
];

// 仓库顶层目录（GitHub API ListTopDirs 返回）
export const MOCK_REPO_DIRS: Record<string, string[]> = {
  "example-org/demo-app": [
    "geass_auth/",
    "geass_gateway/",
    "geass_media/",
    "geass_user/",
    "geass_favorites/",
    "geass_history/",
    "geass_web/",
    "geass_common/",
  ],
  "example-org/atlhyper": [
    "atlhyper_master_v2/",
    "atlhyper_agent_v2/",
    "atlhyper_web/",
    "common/",
    "model_v3/",
  ],
};

export function mockGetRepoDirs(repo: string) {
  return MOCK_REPO_DIRS[repo] || [];
}

export function mockGetGitHubConnection() {
  return MOCK_GITHUB_CONNECTION;
}

export function mockGetAuthorizedRepos() {
  return MOCK_AUTHORIZED_REPOS;
}
