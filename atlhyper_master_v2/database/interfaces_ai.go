// interfaces_ai.go AI 的对话、消息、服务商、模型、用量上限与报告的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// AIConversationRepository AI 对话接口
type AIConversationRepository interface {
	Create(ctx context.Context, conv *AIConversation) error
	// RecordActivity 对话有了新的回答：累计值在库里相加（同一对话可以同时有几次提问），消息数按库里实有的算，
	// 最后提问时刻记为 at。对话已被删掉时什么也不做
	RecordActivity(ctx context.Context, id int64, usage AIConversationUsage, at time.Time) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*AIConversation, error)
	ListByUser(ctx context.Context, userID int64, limit, offset int) ([]*AIConversation, error)
	// DeleteInactiveBefore 最后一次提问（updated_at）早于 before 的对话连同消息一起删，返回删了几个对话
	DeleteInactiveBefore(ctx context.Context, before time.Time) (int64, error)
}

// AIMessageRepository AI 消息接口
type AIMessageRepository interface {
	Create(ctx context.Context, msg *AIMessage) error
	ListByConversation(ctx context.Context, convID int64) ([]*AIMessage, error)
	DeleteByConversation(ctx context.Context, convID int64) error
	// ClearToolContentBefore 早于 before 的内容档工具结果清原文（行保留），返回清了几行
	ClearToolContentBefore(ctx context.Context, before time.Time) (int64, error)
}

// AIProviderRepository AI 提供商配置接口
type AIProviderRepository interface {
	Create(ctx context.Context, p *AIProvider) error
	Update(ctx context.Context, p *AIProvider) error
	Delete(ctx context.Context, id int64) error // 软删除，同时清空 API Key（没有恢复已删除的入口，再用要重新添加）
	GetByID(ctx context.Context, id int64) (*AIProvider, error)
	List(ctx context.Context) ([]*AIProvider, error) // deleted_at IS NULL

	// 角色路由
	UpdateRoles(ctx context.Context, id int64, roles []string) error
	FindByRole(ctx context.Context, role string) (*AIProvider, error)

	// 统计更新
	IncrementUsage(ctx context.Context, id int64, requests, tokens int64, cost float64) error
	UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error
}

// AIProviderModelRepository 提供商模型管理接口
type AIProviderModelRepository interface {
	Create(ctx context.Context, m *AIProviderModel) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*AIProviderModel, error)
	ListByProvider(ctx context.Context, provider string) ([]*AIProviderModel, error)
	ListAll(ctx context.Context) ([]*AIProviderModel, error)
	GetDefaultModel(ctx context.Context, provider string) (*AIProviderModel, error)
}

// ==================== AI Role Budget Repository 接口 ====================

// AIRoleBudgetRepository 角色预算接口
type AIRoleBudgetRepository interface {
	Get(ctx context.Context, role string) (*AIRoleBudget, error)
	ListAll(ctx context.Context) ([]*AIRoleBudget, error)
	Upsert(ctx context.Context, budget *AIRoleBudget) error
	Delete(ctx context.Context, role string) error
	IncrementUsage(ctx context.Context, role string, usage AIBudgetUsage) error
	// ResetDailyUsage / ResetMonthlyUsage 只在库里记的上次重置早于 periodStart（或从没重置过）时清零并把重置时间记为 now，
	// 判断与清零是同一条语句；返回这次是否清了（false = 本期已经有人清过，库里的用量是本期的）
	ResetDailyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error)
	ResetMonthlyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error)
}

// ==================== AI Report Repository 接口 ====================

// AIReportRepository AI 分析报告接口
type AIReportRepository interface {
	Create(ctx context.Context, report *AIReport) error
	// CreateIfIncident 同 Create，另要写入的那一刻事件仍是 mark 的样子（核对与写入是同一条 INSERT）；已经变了时不写、返回 false
	CreateIfIncident(ctx context.Context, report *AIReport, mark IncidentMark) (bool, error)
	// ListByIncident 新的在前（次序见 AIReport.NewerThan）
	ListByIncident(ctx context.Context, incidentID string) ([]*AIReport, error)
	// LatestFindings 一个集群里各起事件最近一次深度分析的结论（事件号 → 只填编号、原因那段文字与结构化结论）：列表一次读完
	LatestFindings(ctx context.Context, clusterID string) (map[string]*AIReport, error)
	// GetByID 一份报告；没有时 (nil, nil)
	GetByID(ctx context.Context, id int64) (*AIReport, error)
	ListByCluster(ctx context.Context, clusterID, role string, limit int) ([]*AIReport, error)
	CountByClusterAndRole(ctx context.Context, clusterID, role string, since time.Time) (int, error)
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
	// ClearStepContentBefore 早于 before 的深度分析报告：调查步骤里内容档的结果摘要清空（标「已过保留期」），返回改了几份报告
	ClearStepContentBefore(ctx context.Context, before time.Time) (int64, error)
	UpdateInvestigationSteps(ctx context.Context, id int64, steps string) error
	UpdateResult(ctx context.Context, id int64, report *AIReport) error
	// ReplaceTrigger 第 id 行的触发还是 from 时改成 to；返回改了几行（已不是 from 时为 0）
	ReplaceTrigger(ctx context.Context, id int64, from, to string) (int64, error)
	// ClearOutdated 第 id 行的 Outdated 还是 from 时清空；返回这次是否清了
	ClearOutdated(ctx context.Context, id int64, from string) (bool, error)
}

// AIConversationDialect AI 对话 SQL 方言
type AIConversationDialect interface {
	Insert(conv *AIConversation) (query string, args []any)
	RecordActivity(id int64, usage AIConversationUsage, at time.Time) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUser(userID int64, limit, offset int) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIConversation, error)
	// DeleteInactiveBefore 先删消息、再删对话的两条语句（参数都是 before 的时刻）
	DeleteInactiveBefore() (deleteMessages, deleteConversations string)
}

// AIMessageDialect AI 消息 SQL 方言
type AIMessageDialect interface {
	Insert(msg *AIMessage) (query string, args []any)
	SelectByConversation(convID int64) (query string, args []any)
	DeleteByConversation(convID int64) (query string, args []any)
	ClearToolContentBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIMessage, error)
}

// AIProviderDialect AI 提供商 SQL 方言
type AIProviderDialect interface {
	Insert(p *AIProvider) (query string, args []any)
	Update(p *AIProvider) (query string, args []any)
	// Delete 软删除，同时清空 API Key
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectAll() (query string, args []any)
	// SelectAllIncludingDeleted 连同软删除的行（换加密密钥后重新加密时整张表都看；软删除的行删除时已清空 API Key，空值不写）
	SelectAllIncludingDeleted() (query string, args []any)
	UpdateRoles(id int64, rolesJSON string) (query string, args []any)
	IncrementUsage(id int64, requests, tokens int64, cost float64) (query string, args []any)
	UpdateStatus(id int64, status, errorMsg string) (query string, args []any)
	// UpdateAPIKey 只改密文（换加密密钥后重新加密用），⛔ 不动其他字段与 updated_at
	UpdateAPIKey(id int64, sealedAPIKey string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIProvider, error)
}

// AIProviderModelDialect 提供商模型 SQL 方言
type AIProviderModelDialect interface {
	Insert(m *AIProviderModel) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByProvider(provider string) (query string, args []any)
	SelectAll() (query string, args []any)
	SelectDefault(provider string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIProviderModel, error)
}

// AIRoleBudgetDialect 角色预算 SQL 方言
type AIRoleBudgetDialect interface {
	Upsert(b *AIRoleBudget) (query string, args []any)
	SelectByRole(role string) (query string, args []any)
	SelectAll() (query string, args []any)
	Delete(role string) (query string, args []any)
	IncrementUsage(role string, usage AIBudgetUsage) (query string, args []any)
	ResetDailyUsage(role string, periodStart, now time.Time) (query string, args []any)
	ResetMonthlyUsage(role string, periodStart, now time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIRoleBudget, error)
}

// AIReportDialect AI 分析报告 SQL 方言
type AIReportDialect interface {
	Insert(r *AIReport) (query string, args []any)
	InsertIfIncident(r *AIReport, mark IncidentMark) (query string, args []any)
	SelectByIncident(incidentID string) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByCluster(clusterID, role string, limit int) (query string, args []any)
	CountByClusterAndRole(clusterID, role string, since time.Time) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ClearStepContentBefore(before time.Time) (query string, args []any)
	UpdateInvestigationSteps(id int64, steps string) (query string, args []any)
	UpdateResult(id int64, r *AIReport) (query string, args []any)
	ReplaceTrigger(id int64, from, to string) (query string, args []any)
	ClearOutdated(id int64, from string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIReport, error)
}
