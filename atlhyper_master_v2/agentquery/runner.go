// Package agentquery 经指令通道向 Agent 做只读查询（ClickHouse 里的数据只有 Agent 查得到）。
// 页面查询有短缓存；同时到达的相同查询只发一条指令、共享结果；失败不缓存。
// 给不在网关里、又要按需取 Agent 数据的模块用（如故障链、回答里的引用）。
package agentquery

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
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("AgentQuery")

// 等待 Agent 结果的上限、缓存条数的上限
const (
	queryTimeout    = 30 * time.Second
	maxCacheEntries = 256
)

// ErrInvalidQuery 查询条件不合格（指令参数校验没过），由请求方修正
var ErrInvalidQuery = errors.New("查询条件不合格")

// AgentError Agent 执行了查询但失败，只带失败类别（command 的结果代码）。
// 原始错误只进日志，⛔ 不往外传：原文里可能有 SQL 片段与内部地址
type AgentError struct{ Code string }

func (e *AgentError) Error() string { return "agent query failed: " + e.Code }

// CommandRunner 下发指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

type cacheEntry struct {
	data      json.RawMessage
	expiresAt time.Time
}

// Runner 带缓存与合并的只读查询
type Runner struct {
	cmds  CommandRunner
	now   func() time.Time
	group singleflight.Group

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewAgentQueryRunner 创建查询执行器
func NewAgentQueryRunner(cmds CommandRunner) *Runner {
	return &Runner{cmds: cmds, now: time.Now, cache: map[string]cacheEntry{}}
}

// Run 执行查询，返回 Agent 给的 JSON。ttl 为 0 时不缓存。
// 指令本身不随某一个调用方的取消而取消（结果是几个调用方共享的，上限是 queryTimeout）；
// 调用方的期限到了就不再等，返回 ctx 的错误
func (r *Runner) Run(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	if err := q.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrInvalidQuery, err)
	}
	params := q.ToParams()
	b, _ := json.Marshal(params) // 由结构体转来的 map，编码不会失败
	sum := sha256.Sum256(b)
	key := fmt.Sprintf("%s:%s:%x", clusterID, action, sum[:12])
	if data, ok := r.cached(key); ok {
		return data, nil
	}
	done := r.group.DoChan(key, func() (any, error) {
		if data, ok := r.cached(key); ok {
			return data, nil
		}
		res, err := r.cmds.ExecuteCommandSync(context.WithoutCancel(ctx), &model.CreateCommandRequest{
			ClusterID: clusterID, Action: action, Params: params, Source: command.SourceWeb,
		}, queryTimeout)
		if err != nil {
			return nil, err
		}
		if !res.Success {
			code := res.Code
			if !command.IsKnownResultCode(code) {
				code = command.CodeFailed
			}
			log.Warn("Agent 查询失败", "cluster", clusterID, "action", action, "command", res.CommandID, "code", code, logger.KeyAgentError, res.Error)
			return nil, &AgentError{Code: code}
		}
		data := json.RawMessage(res.Output)
		if ttl > 0 {
			r.store(key, data, ttl)
		}
		return data, nil
	})
	select {
	case res := <-done:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.(json.RawMessage), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// RunInto 同 Run，结果解析进 out
func (r *Runner) RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error {
	raw, err := r.Run(ctx, clusterID, action, q, ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析 Agent 的结果（%s）: %w", action, err)
	}
	return nil
}

func (r *Runner) cached(key string) (json.RawMessage, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.cache[key]
	if !ok || r.now().After(e.expiresAt) {
		return nil, false
	}
	return e.data, true
}

// store 满了先清掉过期的，还满就整个清空（缓存只为挡住短时间内的重复查询）
func (r *Runner) store(key string, data json.RawMessage, ttl time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if len(r.cache) >= maxCacheEntries {
		for k, e := range r.cache {
			if now.After(e.expiresAt) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= maxCacheEntries {
			r.cache = map[string]cacheEntry{}
		}
	}
	r.cache[key] = cacheEntry{data: data, expiresAt: now.Add(ttl)}
}

// ResultCode Agent 给的失败类别（command 的结果代码）
func (e *AgentError) ResultCode() string { return e.Code }

// 一次查询为什么没拿到结果（调用方按它写给人看的原因）
const (
	FailureOffline = "offline" // 集群的 Agent 不在线：指令发不出去
	FailureTimeout = "timeout" // 等 Agent 超时，或 Agent 那边的查询超时
	FailureOther   = "failed"  // 其余：Agent 执行了但失败、参数不合格等
)

// FailureOf 查询错误的类别。认得出 Agent 的结果代码的错误（实现 ResultCode）按代码判超时；
// 集群不在线、等结果超时、调用方的期限到了各自成类
func FailureOf(err error) string {
	var coded interface{ ResultCode() string }
	switch {
	case errors.Is(err, model.ErrClusterOffline):
		return FailureOffline
	case errors.Is(err, mq.ErrWaitTimeout), errors.Is(err, mq.ErrNotDelivered), errors.Is(err, context.DeadlineExceeded):
		return FailureTimeout
	case errors.As(err, &coded) && coded.ResultCode() == command.CodeTimeout:
		return FailureTimeout
	}
	return FailureOther
}
