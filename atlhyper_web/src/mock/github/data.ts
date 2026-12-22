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

export type MockAuthorizedRepo = GitHubRepo;

export const MOCK_AUTHORIZED_REPOS: MockAuthorizedRepo[] = [
  { fullName: "example-org/demo-app", defaultBranch: "main", private: false, mappingEnabled: true },
  { fullName: "example-org/cluster-config", defaultBranch: "main", private: true, mappingEnabled: true },
  { fullName: "example-org/atlhyper", defaultBranch: "main", private: false, mappingEnabled: false },
];
