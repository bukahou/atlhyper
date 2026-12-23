// types_github.go GitHub 安装与仓库配置。

package database

import "time"

// ==================== GitHub Integration 模型定义 ====================

// GitHubInstallation GitHub App 安装记录
type GitHubInstallation struct {
	ID             int64     `json:"id"`
	InstallationID int64     `json:"installationId"`
	AccountLogin   string    `json:"accountLogin"`
	CreatedAt      time.Time `json:"createdAt"`
}

// RepoConfig 仓库映射配置
type RepoConfig struct {
	ID             int64     `json:"id"`
	Repo           string    `json:"repo"`
	MappingEnabled bool      `json:"mappingEnabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
