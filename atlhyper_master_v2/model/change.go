// atlhyper_master_v2/model/change.go
// 变更时间线：快照比对发现的变更 + AtlHyper 下发的写指令
package model

import (
	"encoding/json"
	"time"
)

// ChangeListQuery 变更时间线的查询条件（已校验过）
type ChangeListQuery struct {
	ClusterID string
	From      time.Time // 含
	To        time.Time // 不含
	EntityKey string    // namespace/type/name；空 = 不限
	Kinds     []string  // 空 = 不限
	Limit     int
	// WithActor 调用方能不能看到操作人（指令历史的权限）；不能时 actor 置空
	WithActor bool
}

// ChangeListResponse GET /api/v2/changes
type ChangeListResponse struct {
	Items []ChangeItem `json:"items"` // 按时间倒序，最多 limit 条
	Total int64        `json:"total"` // 时间窗内满足条件的总条数（可能多于 items）
}

// ChangeItem 一条变更
type ChangeItem struct {
	ID     string          `json:"id"`
	At     string          `json:"at"` // RFC 3339（UTC）
	Kind   string          `json:"kind"`
	Entity ChangeEntity    `json:"entity"`
	Detail json.RawMessage `json:"detail"` // 前后差别；不含配置内容
	Actor  string          `json:"actor"`  // 操作人；K8s 侧发现的、或调用方无权看时为空
	Source string          `json:"source"` // k8s / atlhyper
}

// ChangeEntity 变更落在哪个对象上
type ChangeEntity struct {
	Key       string `json:"key"` // namespace/type/name（集群级对象用 _cluster 占位）
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// 代码改动（S4 错误详情「最近的代码改动」、变更时间线里发布带进来的提交）
const (
	CodeByRelease    = "release"     // 按发布前后镜像标签里的提交号比较
	CodeByTimeWindow = "time_window" // 标签里没有提交号：按时间列出仓库的提交
	CodeNone         = "none"        // 列不出来，原因见 Reason

	CodeNoRepo         = "no_repo"           // 这个服务没有对应的仓库
	CodeRepoNotAllowed = "repo_not_readable" // 私有仓库不在可读名单里，或确认不了是否公开
	CodeGitHubFailed   = "github_failed"     // 查 GitHub 失败
	CodeNoGitHub       = "github_not_connected"
	CodeNoCommitInTag  = "no_commit_in_tag" // 只看某次发布时：镜像标签里没有提交号
	CodeNoWorkload     = "no_workload"      // 只看某次发布时：认不出这个服务的工作负载
	CodeNoRelease      = "no_release"       // 只看某次发布时：这段时间里没有这个工作负载的发布记录
)

// CodeChanges 一个服务在一段时间前后的代码改动
type CodeChanges struct {
	Repo     string        `json:"repo"`
	Method   string        `json:"method"`
	Reason   string        `json:"reason"` // Method 为 none 时的原因；否则为空串
	From     string        `json:"from"`
	To       string        `json:"to"`
	Releases []CodeRelease `json:"releases"` // release 时：这段时间里的发布，新的在前
	Commits  []CodeCommit  `json:"commits"`  // time_window 时：仓库在这段时间里的提交，新的在前
}

// CodeRelease 一次发布带进来的提交
type CodeRelease struct {
	At        string       `json:"at"`
	Workload  string       `json:"workload"` // 实体键 namespace/类型小写/名字
	Container string       `json:"container"`
	FromImage string       `json:"fromImage"`
	ToImage   string       `json:"toImage"`
	Commits   []CodeCommit `json:"commits"` // 按时间从新到旧
	Truncated bool         `json:"truncated"`
}

// CodeCommit 一个提交（只有说明的第一行）
type CodeCommit struct {
	SHA    string `json:"sha"` // 前 7 位
	Title  string `json:"title"`
	Author string `json:"author"`
	At     string `json:"at"`
	URL    string `json:"url"`
}
