// Package codehost 读代码托管（今天只有 GitHub）：目录树、文件、按行追溯、提交、两个提交的比较、按路径列提交、代码搜索、仓库可见性。
//
// 调用方（定位到代码、代码改动、AI 的代码工具）只认 CodeHost；GitHub 的实现在 githubhost（REST 用 go-github，按行追溯用 GraphQL）。
// NewCachedCodeHost 包一层：按内容寻址的结果（提交号定下的目录树、文件、追溯、比较）放进程内缓存，一次请求的调用次数有上限。
package codehost

import "context"

// CodeHost 读代码托管。仓库写 owner/name；提交号 7–40 位十六进制；路径是仓库内的相对路径（⛔ 不许 . / .. / 空段）
type CodeHost interface {
	// ResolveCommit 提交号（7–40 位）或分支名 → 完整提交号
	ResolveCommit(ctx context.Context, repo, ref string) (string, error)
	// Tree 一个提交（完整提交号）下的全部文件路径；GitHub 给不全时 Truncated
	Tree(ctx context.Context, repo, sha string) (*Tree, error)
	// ReadFile 读一个文件；ref 可以是提交号或分支名（空 = 默认分支）
	ReadFile(ctx context.Context, repo, path, ref string) (*File, error)
	// Blame 一个提交（完整提交号）下一个文件的按行追溯：每段行改它的最后一个提交
	Blame(ctx context.Context, repo, sha, path string) ([]BlameRange, error)
	// GetCommit 一个提交：说明、作者、改了哪些文件与内容（GitHub 只给第一页的文件）
	GetCommit(ctx context.Context, repo, sha string) (*CommitDetail, error)
	// CompareCommits base...head：head 相对 base 的状态（ahead / identical / behind / diverged）与 base 之后到 head 为止的提交（按时间从旧到新）
	CompareCommits(ctx context.Context, repo, base, head string) (*Comparison, error)
	// ListCommits 从 Ref（空 = 默认分支）往回列提交，可按路径与时间筛；新的在前
	ListCommits(ctx context.Context, repo string, q CommitQuery) ([]Commit, error)
	// SearchCode 代码搜索（GitHub 只搜默认分支，每分钟 10 次）：命中的文件路径
	SearchCode(ctx context.Context, repo, query string) ([]CodeSearchResult, error)
	// IsPrivateRepo 仓库是不是私有
	IsPrivateRepo(ctx context.Context, repo string) (bool, error)
}
