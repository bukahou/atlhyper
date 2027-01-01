// atlhyper_master_v2/github/interfaces.go
// GitHub 集成模块 — 接口定义（GitHub App 的身份与安装；读仓库的代码在 codehost）
package github

import (
	"context"
	"net/http"
)

// Client GitHub App 的安装：安装范围里的仓库、给读仓库那一层（codehost）用的认证客户端
type Client interface {
	ListRepos(ctx context.Context, installationID int64) ([]Repository, error)
	// InstallationHTTPClient 以安装令牌认证的 HTTP 客户端
	InstallationHTTPClient() *http.Client
}

// InstallationManager GitHub App 的安装管理（以 App JWT 身份调用，与上面的仓库读取能力分开）
type InstallationManager interface {
	AuthURL(state string) string
	SetInstallationID(id int64)
	GetAppOwner(ctx context.Context) (string, error) // App 所有者账号：只有它名下的安装才允许接入
	GetInstallationAccount(ctx context.Context, installationID int64) (string, error)
	ListInstallations(ctx context.Context) ([]Installation, error)
}
