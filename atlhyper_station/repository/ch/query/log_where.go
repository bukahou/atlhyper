// log_where.go 日志列表、总数与柱图共用的筛选条件。

package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/log"
)

// buildWhere 构建 WHERE 子句和参数
// 起止时间解析失败时返回错误：不能退化成没有时间条件的全表扫描
func (r *logRepository) buildWhere(since int64, opts repository.LogQueryOptions) (string, []any, error) {
	var conditions []string
	var args []any

	// 绝对时间范围（brush 选区）优先于相对时间
	// 前端传 ISO 8601 字符串，需解析为 time.Time 以兼容 ClickHouse DateTime64(9)
	if opts.StartTime != "" && opts.EndTime != "" {
		startT, err := time.Parse(time.RFC3339Nano, opts.StartTime)
		if err != nil {
			return "", nil, fmt.Errorf("start_time 不是 RFC 3339 时间: %w", err)
		}
		endT, err := time.Parse(time.RFC3339Nano, opts.EndTime)
		if err != nil {
			return "", nil, fmt.Errorf("end_time 不是 RFC 3339 时间: %w", err)
		}
		conditions = append(conditions, "Timestamp >= ?", "Timestamp <= ?")
		args = append(args, startT, endT)
	} else if opts.TraceId == "" {
		// 有 TraceId 时跳过时间条件（TraceId 是精确匹配，不需要时间窗口限制）
		conditions = append(conditions, fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", since))
	}

	if opts.Query != "" {
		conditions = append(conditions, "Body LIKE ?")
		args = append(args, "%"+opts.Query+"%")
	}
	if opts.Service != "" {
		conditions = append(conditions, "ServiceName = ?")
		args = append(args, opts.Service)
	}
	if opts.AppOnly {
		conditions = append(conditions, logOfService)
	}
	if opts.ContainerOnly {
		conditions = append(conditions, "ServiceName = ''")
	}
	scopeCond, scopeArgs := sqlpart.ScopeConds(apm.ServiceScope{Namespace: opts.Namespace, Env: opts.Env, EnvGroup: opts.EnvGroup})
	conditions, args = append(conditions, scopeCond...), append(args, scopeArgs...)
	if len(opts.ExcludeNamespaces) > 0 {
		conditions = append(conditions, sqlpart.ServiceNamespaceExpr("")+" NOT IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(opts.ExcludeNamespaces)), ", ")+")")
		for _, ns := range opts.ExcludeNamespaces {
			args = append(args, ns)
		}
	}
	if opts.Level != "" {
		// 级别按类别展开（选「错误」= ERROR、SEVERE、FATAL 与 CRITICAL），与各处的错误计数同一张表
		// 「其他」= 不属于三类的（含没写级别的空串），与计数的归类同一张表
		op, sevs := "IN", log.SeveritiesOf(opts.Level)
		if strings.EqualFold(opts.Level, log.LevelOther) {
			op, sevs = "NOT IN", log.ClassifiedSeverities()
		}
		conditions = append(conditions, "SeverityText "+op+" ("+strings.TrimSuffix(strings.Repeat("?, ", len(sevs)), ", ")+")")
		for _, s := range sevs {
			args = append(args, s)
		}
	}
	if opts.Scope != "" {
		conditions = append(conditions, "ScopeName = ?")
		args = append(args, opts.Scope)
	}
	if opts.TraceId != "" {
		conditions = append(conditions, "TraceId = ?")
		args = append(args, opts.TraceId)
	}
	if opts.SpanId != "" {
		conditions = append(conditions, "SpanId = ?")
		args = append(args, opts.SpanId)
	}

	if len(conditions) == 0 {
		return "", args, nil
	}
	return "WHERE " + strings.Join(conditions, " AND "), args, nil
}

// countWithheldContainerLogs 只要应用日志时，同样的时间段与筛选下另有几条容器日志没给；没限定时为 nil。
// ⛔ 不按关键词数：按了的话，看不到正文的人能逐个试出里面有没有某个词
func (r *logRepository) countWithheldContainerLogs(ctx context.Context, since int64, opts repository.LogQueryOptions) (*int64, error) {
	if !opts.AppOnly {
		return nil, nil
	}
	var n int64
	// 按服务、按链路或某一段筛的，里面本来就没有容器日志（采集器只知道是哪个容器打的）
	if opts.Service != "" || opts.TraceId != "" || opts.SpanId != "" {
		return &n, nil
	}
	opts.AppOnly, opts.Query = false, ""
	where, args, err := r.buildWhere(since, opts)
	if err != nil {
		return nil, err
	}
	if n, err = r.queryCount(ctx, where+" AND "+logOfContainer, args); err != nil {
		return nil, fmt.Errorf("query container log count: %w", err)
	}
	return &n, nil
}
