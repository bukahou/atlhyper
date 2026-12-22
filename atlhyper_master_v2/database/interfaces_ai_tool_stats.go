package database

import (
	"context"
	"time"
)

// AuditToolCallQuery 一段时间里经某个入口（审计的来源，如 mcp）发起的工具调用；ClusterID 为空不按集群筛
type AuditToolCallQuery struct {
	Source    string
	Resource  string
	ClusterID string
	Since     time.Time // 含
	Until     time.Time // 不含
}

// AuditToolCallCount 同一个工具、同一种结果、同样耗时的几次
type AuditToolCallCount struct {
	Path       string // 审计的路径（工具名经 toolbase.ToolOfAuditPath 取）
	Code       string // 失败类别；空串 = 成功
	DurationMs int64
	Count      int
	// ResultChars / Sized 记下了结果大小的几次合计多少字符、是几次（改版前的行没记）
	ResultChars int64
	Sized       int
}

// ReusedConclusions 一段时间里自动深度分析沿用上一份结论、没有再做的：几次、按上一份各用了多少 token 合计
type ReusedConclusions struct {
	Count  int
	Tokens int64
}

// AIToolStatsRepository 「AI 应用」页按工具那一栏从库里数的（只读；AtlHyper 自己的 AI 调工具从链路来，不在这里）
type AIToolStatsRepository interface {
	CountToolCalls(ctx context.Context, q AuditToolCallQuery) ([]AuditToolCallCount, error)
	// SumReusedConclusions skipReason 是时间线「没有自动调查」那一条的原因码
	SumReusedConclusions(ctx context.Context, clusterID, eventType, skipReason string, since, until time.Time) (ReusedConclusions, error)
}

// AIToolStatsDialect 上面两种统计的 SQL 方言
type AIToolStatsDialect interface {
	CountToolCalls(q AuditToolCallQuery) (query string, args []any)
	SumReusedConclusions(clusterID, eventType, skipReason string, since, until time.Time) (query string, args []any)
}
