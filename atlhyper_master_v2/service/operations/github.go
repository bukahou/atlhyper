// atlhyper_master_v2/service/operations/github.go
// OpsGitHub 实现 — GitHub 集成的写入
//
// settings/github.go 的写入都经这里，Gateway 不直接访问数据库。
package operations

import (
	"context"

	"AtlHyper/atlhyper_master_v2/database"
)

// GitHubService GitHub 集成的写入操作
type GitHubService struct {
	githubInstallRepo database.GitHubInstallationRepository
	repoServiceRepo   database.RepoServiceRepository
}

// NewGitHubService 创建 GitHubService
func NewGitHubService(githubInstallRepo database.GitHubInstallationRepository, repoServiceRepo database.RepoServiceRepository) *GitHubService {
	return &GitHubService{githubInstallRepo: githubInstallRepo, repoServiceRepo: repoServiceRepo}
}

func (s *GitHubService) ReplaceRepoServices(ctx context.Context, repo string, services []database.RepoService) error {
	return s.repoServiceRepo.Replace(ctx, repo, services)
}

func (s *GitHubService) UpsertGitHubInstallation(ctx context.Context, inst *database.GitHubInstallation) error {
	return s.githubInstallRepo.Upsert(ctx, inst)
}

func (s *GitHubService) DeleteGitHubInstallation(ctx context.Context) error {
	return s.githubInstallRepo.Delete(ctx)
}
