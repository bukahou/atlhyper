// types_github.go GitHub 安装记录。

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
