// Package codechanges 代码改动：一个服务在一段时间前后带进来了哪些提交（错误详情「最近的代码改动」、变更时间线里的发布）。
//
// 按发布前后镜像标签里的提交号比较（dev-<sha7>、v1.0.0-<sha7> 这类，「标签@摘要」也认，规则见 codelocate/source）；标签里没有提交号
// （含末尾数字形状像提交号、仓库里却没有的）或比较失败时，退回按时间列出这段时间里的提交——从线上的提交往回列（认不出线上提交、
// 或它不在仓库里时按默认分支）。仓库与线上提交取自 codelocate（代码来源）；私有仓库要在可读名单里（与 AI 的代码工具同一份）。
package codechanges

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/codelocate"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// CodeChanges 对外入口（网关只认它）
type CodeChanges interface {
	Changes(ctx context.Context, q Query) (*model.CodeChanges, error)
}

// Query 哪个服务、哪段时间（[From, To]，最长 MaxWindow；发布往前多找 Lookback）
type Query struct {
	ClusterID, Namespace, Service string
	// Env 按服务问时这个服务的环境（空串 = 没报环境）；nil = 不分环境（与加环境之前一样）
	Env *string
	// Workload 按工作负载问（实体键 namespace/类型/名字，变更时间线里的发布给它）；给了时不用 Namespace、Service
	Workload string
	From, To time.Time
	// ReleaseOnly 只看 [From, To] 里的发布（不往前多找、标签里没有提交号时不退回按时间）：变更时间线里看某一次发布带进来的提交
	ReleaseOnly bool
}

// ErrInvalidQuery 时间段不合格
var ErrInvalidQuery = errors.New("时间段不合格")

// GitHubCommits 读提交（github.Client 满足）
type GitHubCommits interface {
	CompareCommits(ctx context.Context, repo, base, head string) (*github.CommitRange, error)
	ListCommitsInRange(ctx context.Context, repo, branch string, since, until time.Time, limit int) ([]github.Commit, error)
}

// RepoScope 这个仓库能不能读（公开的能，私有的要在名单里；aitools.GitHubRepoScope 满足）
type RepoScope interface {
	Check(ctx context.Context, repo string) error
}

// RepoLocator 服务（或工作负载）的仓库与线上提交（codelocate.Locator 满足）
type RepoLocator interface {
	RepoForService(ctx context.Context, clusterID, namespace, name string, env *string) (codelocate.RepoChoice, error)
	RepoForWorkload(ctx context.Context, clusterID, workload string) (codelocate.RepoChoice, error)
}

// ChangeLister 变更记录（发布）
type ChangeLister interface {
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
}

// SnapshotReader 集群快照（找服务的工作负载）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// Deps 依赖；GitHub 为 nil 时一律返回「没接 GitHub」
type Deps struct {
	GitHub    GitHubCommits
	Scope     RepoScope
	Sources   RepoLocator
	Changes   ChangeLister
	Snapshots SnapshotReader
}
