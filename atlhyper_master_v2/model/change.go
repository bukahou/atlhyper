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
	// Namespace 只看这个命名空间里的对象（设置的修改不在命名空间里，筛了就不列）；空 = 不限
	Namespace string
	// Origins 只看这些来源（changes.Origin*）；空 = 不限
	Origins []string
	Limit   int
	// Offset 跳过最新的多少条（翻页：调用方固定时间窗往前取）
	Offset int
	// WithActor 调用方能不能看到操作人（指令历史的权限）；不能时 actor 置空
	WithActor bool
	// WithAudit 调用方有审计权限：设置的修改给出谁改的、前后的值、告警条件的名字
	WithAudit bool
}

// ChangeListResponse GET /api/v2/changes
type ChangeListResponse struct {
	Items []ChangeItem `json:"items"` // 按时间倒序，最多 limit 条
	Total int64        `json:"total"` // 时间窗内满足条件的总条数（可能多于 items）
	// NextOffset 还有更早的：用同一个时间窗与这个 offset 取下一页；没有了为 null
	NextOffset *int `json:"nextOffset"`
	// Filters 可以筛的种类与来源（页面的可选项）
	Filters ChangeFilters `json:"filters"`
	// Window 这一页取的哪段时间（没给时间窗时是默认的最近 24 小时；按对象看时是整个保留期）
	Window DataWindow `json:"window"`
}

// ChangeFilters 变更时间线可以筛的种类与来源
type ChangeFilters struct {
	Kinds   []string `json:"kinds"`
	Origins []string `json:"origins"`
}

// ChangeItem 一条变更
type ChangeItem struct {
	ID     string          `json:"id"`
	At     string          `json:"at"` // RFC 3339（UTC）
	Kind   string          `json:"kind"`
	Entity ChangeEntity    `json:"entity"`
	Detail json.RawMessage `json:"detail"` // 前后差别；不含配置内容
	Actor  string          `json:"actor"`  // 操作人；K8s 侧发现的、或调用方无权看时为空
	Source string          `json:"source"` // k8s / atlhyper：记录从哪来
	Origin string          `json:"origin"` // 谁做的（changes.Origin*）
	// Related 只在故障链里：为什么与这起事件有关（入口路径上的组件）；其余为空
	Related *Phrase `json:"related,omitempty"`
	// BeforeStartSeconds 只在故障链里：比开始（复发过的是这一轮的起点）早多久（秒）；不早于开始为空
	BeforeStartSeconds *int64 `json:"beforeStartSeconds,omitempty"`
}

// SettingField 一项设置改前改后的值（只给有审计权限的人）；From 为 null = 更早的值没有记录（默认值或已过保留期）
type SettingField struct {
	Key  string  `json:"key"`
	From *string `json:"from"`
	To   string  `json:"to"`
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
	CodeByTimeWindow = "time_window" // 按两版的提交号比不出来（原因见 Reason）：按时间列出仓库的提交
	CodeNone         = "none"        // 列不出来，原因见 Reason

	CodeNoRepo         = "no_repo"           // 这个服务没有对应的仓库
	CodeRepoNotAllowed = "repo_not_readable" // 私有仓库不在可读名单里，或确认不了是否公开
	CodeGitHubFailed   = "github_failed"     // 查 GitHub 失败
	CodeNoGitHub       = "github_not_connected"
	CodeNoCommitInTag  = "no_commit_in_tag" // 镜像标签里没有提交号
	CodeSameCommit     = "same_commit"      // 发布前后是同一个提交（只换了镜像仓库、重新构建）
	CodeNoWorkload     = "no_workload"      // 认不出这个服务的工作负载
	CodeNoRelease      = "no_release"       // 这段时间里没有这个工作负载的发布记录
)

// CodeChanges 一个服务在一段时间前后的代码改动
type CodeChanges struct {
	Repo     string        `json:"repo"`
	Method   string        `json:"method"`
	Reason   string        `json:"reason"` // none 时为什么列不出来，time_window 时为什么没按两版的提交号比；release 时为空串
	From     string        `json:"from"`
	To       string        `json:"to"`
	Releases []CodeRelease `json:"releases"` // release 时：这段时间里的发布，新的在前
	Commits  []CodeCommit  `json:"commits"`  // time_window 时：仓库在这段时间里的提交，新的在前
	// Revision time_window 时从哪个线上提交往回列的（RevisionBasis 是它的依据：image / resource / version）；
	// 空 = 按默认分支列（认不出线上提交、滚动发布中、它不在仓库里）
	Revision      string `json:"revision"`
	RevisionBasis string `json:"revisionBasis"`
}

// CodeRelease 一次发布带进来的提交
type CodeRelease struct {
	At        string       `json:"at"`       // 工作负载的模板开始变更的时刻；新版本的 Pod 跑起来要晚一点（见 CodeLiveSince）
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
