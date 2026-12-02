package errorgroups

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// 经 Agent 查询的等待上限、页面查询的缓存期与缓存条数上限
const (
	queryTimeout    = 30 * time.Second
	pageCacheTTL    = 30 * time.Second
	maxCacheEntries = 200
)

// ErrAgentQuery Agent 执行了查询但失败（原因只进日志，⛔ 不往外传：原文里可能有 SQL 片段）
var ErrAgentQuery = errors.New("Agent 查询失败")

// ErrInvalidQuery 查询条件不合格（指令参数校验没过）
var ErrInvalidQuery = errors.New("查询条件不合格")

type cacheEntry struct {
	data      json.RawMessage
	expiresAt time.Time
}

// agentQuery 经指令通道的只读查询：页面查询有短缓存，同时到达的相同查询只发一条指令
type agentQuery struct {
	cmds  CommandRunner
	now   func() time.Time
	group singleflight.Group

	mu    sync.Mutex
	cache map[string]cacheEntry
}

func newAgentQuery(cmds CommandRunner, now func() time.Time) *agentQuery {
	return &agentQuery{cmds: cmds, now: now, cache: map[string]cacheEntry{}}
}

// run ttl = 0 不缓存；失败结果一律不缓存。
// 指令本身按 queryTimeout 跑完（同时到达的调用方共用一条，结果照常进缓存）；调用方的 ctx 到期就先返回，不陪着等
func (q *agentQuery) run(ctx context.Context, clusterID, action string, p command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrInvalidQuery, err)
	}
	params := p.ToParams()
	b, _ := json.Marshal(params) // map[string]any 由结构体转来，编码不会失败
	sum := sha256.Sum256(b)
	key := fmt.Sprintf("%s:%s:%x", clusterID, action, sum[:8])
	if data, ok := q.cached(key); ok {
		return data, nil
	}
	ch := q.group.DoChan(key, func() (any, error) {
		if data, ok := q.cached(key); ok {
			return data, nil
		}
		res, err := q.cmds.ExecuteCommandSync(context.WithoutCancel(ctx), &model.CreateCommandRequest{
			ClusterID: clusterID, Action: action, Params: params, Source: command.SourceWeb,
		}, queryTimeout)
		if err != nil {
			return nil, err
		}
		if !res.Success {
			log.Warn("Agent 查询失败", "cluster", clusterID, "action", action, "code", res.Code, "err", res.Error)
			return nil, ErrAgentQuery
		}
		data := json.RawMessage(res.Output)
		if ttl > 0 {
			q.store(key, data, ttl)
		}
		return data, nil
	})
	select {
	case r := <-ch:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.(json.RawMessage), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (q *agentQuery) cached(key string) (json.RawMessage, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, ok := q.cache[key]
	if !ok || q.now().After(e.expiresAt) {
		return nil, false
	}
	return e.data, true
}

// store 满了先清掉过期的，还满就整个清空（缓存只为挡住短时间内的重复查询）
func (q *agentQuery) store(key string, data json.RawMessage, ttl time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	if len(q.cache) >= maxCacheEntries {
		for k, e := range q.cache {
			if now.After(e.expiresAt) {
				delete(q.cache, k)
			}
		}
		if len(q.cache) >= maxCacheEntries {
			q.cache = map[string]cacheEntry{}
		}
	}
	q.cache[key] = cacheEntry{data: data, expiresAt: now.Add(ttl)}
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
