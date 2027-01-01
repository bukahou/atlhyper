package errorgroups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// pageCacheTTL 页面查询的缓存期
const pageCacheTTL = 30 * time.Second

// ErrAgentQuery Agent 执行了查询但失败（原因只进日志，⛔ 不往外传：原文里可能有 SQL 片段）
var ErrAgentQuery = errors.New("Station 查询失败")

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

// errorGroupsLater 先发出去、用到时再等：页面要的几份互不相干时一起查。没等就返回时查询照常跑完进缓存
func (q *agentQuery) errorGroupsLater(ctx context.Context, clusterID string, p command.QueryTracesParams, ttl time.Duration) func() (*apm.ErrorGroupsResult, error) {
	return sync.OnceValues(startNow(func() (*apm.ErrorGroupsResult, error) { return q.errorGroups(ctx, clusterID, p, ttl) }))
}

// startNow 立刻在另一个协程里做 f；返回的函数等它做完、给它的结果
func startNow[T any](f func() (T, error)) func() (T, error) {
	type outcome struct {
		val T
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		v, err := f()
		done <- outcome{v, err}
	}()
	return func() (T, error) {
		o := <-done
		return o.val, o.err
	}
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

// allGroupsParams 列表页不按服务筛的那一份：「服务」下拉与详情的上下游关联也用它（同一个查询、同一份缓存）
func allGroupsParams(from, to time.Time, rules model.ErrorGroupRules) command.QueryTracesParams {
	return command.QueryTracesParams{TimeWindow: windowParams(from, to), Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups}
}
