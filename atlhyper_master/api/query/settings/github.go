// QueryGitHub 实现 — GitHub 集成的读取
//
// settings/github.go 的读取都经这里，Gateway 不直接访问数据库。
package settings

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// GitHubQuery GitHub 集成查询：App 安装信息（满足 service.QueryGitHub）
type GitHubQuery struct {
	githubInstallRepo database.GitHubInstallationRepository
}

// NewGitHubQuery 创建 GitHubQuery
func NewGitHubQuery(repos GitHubRepos) *GitHubQuery {
	return &GitHubQuery{githubInstallRepo: repos.GitHubInstall}
}

// GitHubRepos GitHub 集成所需的 Repository 集合
// 对应 QueryGitHub 接口的所有方法所需依赖
type GitHubRepos struct {
	GitHubInstall database.GitHubInstallationRepository
}

func (q *GitHubQuery) GetGitHubInstallation(ctx context.Context) (*database.GitHubInstallation, error) {
	return q.githubInstallRepo.Get(ctx)
}
