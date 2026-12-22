package errorgroups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// pageCacheTTL 页面查询的缓存期
const pageCacheTTL = 30 * time.Second

// ErrAgentQuery Agent 执行了查询但失败（原因只进日志，⛔ 不往外传：原文里可能有 SQL 片段）
var ErrAgentQuery = errors.New("Agent 查询失败")

// ErrInvalidQuery 查询条件不合格（指令参数校验没过）
var ErrInvalidQuery = errors.New("查询条件不合格")

// agentQuery 经指令通道的只读查询：缓存与合并交给 agentquery（全 Master 同一份实现），这里只把错误换成本包的两类
type agentQuery struct {
	runner *agentquery.Runner
}

func newAgentQuery(cmds CommandRunner) *agentQuery {
	return &agentQuery{runner: agentquery.NewAgentQueryRunner(cmds)}
}

// ShareQueries 改用全 Master 共用的查询执行器（相同的查询只查一次）；只在装配时调
func (s *Service) ShareQueries(r *agentquery.Runner) { s.query.runner = r }

// run ttl = 0 不缓存；失败结果一律不缓存。指令按 agentquery 的上限跑完（同时到达的调用方共用一条）；调用方的 ctx 到期就先返回
func (q *agentQuery) run(ctx context.Context, clusterID, action string, p command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	data, err := q.runner.Run(ctx, clusterID, action, p, ttl)
	var agentErr *agentquery.AgentError
	switch {
	case errors.Is(err, agentquery.ErrInvalidQuery):
		return nil, fmt.Errorf("%w：%v", ErrInvalidQuery, err)
	case errors.As(err, &agentErr):
		return nil, ErrAgentQuery
	}
	return data, err
}

func (q *agentQuery) errorGroups(ctx context.Context, clusterID string, p command.QueryTracesParams, ttl time.Duration) (*apm.ErrorGroupsResult, error) {
	p.SubAction = command.TraceErrorGroups
	raw, err := q.run(ctx, clusterID, command.ActionQueryTraces, p, ttl)
	if err != nil {
		return nil, err
	}
	var out apm.ErrorGroupsResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析错误合并的结果: %w", err)
	}
	return &out, nil
}

func (q *agentQuery) logs(ctx context.Context, clusterID string, p command.QueryLogsParams, ttl time.Duration) (*logmodel.QueryResult, error) {
	raw, err := q.run(ctx, clusterID, command.ActionQueryLogs, p, ttl)
	if err != nil {
		return nil, err
	}
	var out logmodel.QueryResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析日志: %w", err)
	}
	return &out, nil
}

// windowParams [from, to) → 指令的起止时间
func windowParams(from, to time.Time) command.TimeWindow {
	return command.TimeWindow{StartTime: from.UTC().Format(time.RFC3339), EndTime: to.UTC().Format(time.RFC3339)}
}
