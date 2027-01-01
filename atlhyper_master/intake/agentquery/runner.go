// Package agentquery 经指令通道向 Agent 做只读查询（ClickHouse 里的数据只有 Agent 查得到）。
// 同时到达的相同查询只发一条指令、共享结果；之后一小段时间里再来的用同一份（多久由调用方按数据变化的快慢给），失败不留。
// 全 Master 共用一个 Runner（装配时给各模块），不同页面、不同的人要同一份时也只查一次。
package agentquery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/singleflight"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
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

// answer 一次查询的结果
type answer struct {
	data json.RawMessage
	at   time.Time         // 几点查的：发出指令之前的时刻（结果不会比它更早）
	span trace.SpanContext // 真去查的那一次记的段
}

type cacheEntry struct {
	answer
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

// Run 执行查询，返回 Agent 给的 JSON。ttl 为 0 时不缓存。结果是几点查的见 TrackAge。
// 指令本身不随某一个调用方的取消而取消（结果是几个调用方共享的，上限是 queryTimeout）；
// 调用方的期限到了就不再等，返回 ctx 的错误
func (r *Runner) Run(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	if err := q.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrInvalidQuery, err)
	}
	params := sameInstantSameText(q.ToParams())
	b, _ := json.Marshal(params) // 由结构体转来的 map，编码不会失败
	sum := sha256.Sum256(b)
	key := fmt.Sprintf("%s:%s:%x", clusterID, action, sum[:12])
	if a, ok := r.cached(key); ok {
		noteAge(ctx, a.at)
		return a.data, nil
	}
	ctx, span := startQuerySpan(ctx, action, params)
	asked := false // 这一次真的发了指令（不是等别人发的那一条）
	done := r.group.DoChan(key, func() (any, error) {
		if a, ok := r.cached(key); ok {
			return a, nil
		}
		asked = true
		a := answer{at: r.now(), span: span.SpanContext()}
		res, err := r.cmds.ExecuteCommandSync(context.WithoutCancel(ctx), &model.CreateCommandRequest{
			ClusterID: clusterID, Action: action, Params: params, Source: command.SourceWeb,
		}, queryTimeout)
		if err != nil {
			return a, err
		}
		if !res.Success {
			code := res.Code
			if !command.IsKnownResultCode(code) {
				code = command.CodeFailed
			}
			record := log.Warn
			if code == command.CodeNotConfigured {
				record = log.Debug // 这个集群没有装遥测，本来就没有；定时的检测每分钟都会问到
			}
			record("Station 查询失败", "cluster", clusterID, "action", action, "command", res.CommandID, "code", code, logger.KeyAgentError, res.Error)
			return a, &AgentError{Code: code}
		}
		a.data = json.RawMessage(res.Output)
		if ttl > 0 {
			r.store(key, a, ttl)
		}
		return a, nil
	})
	select {
	case res := <-done:
		a := res.Val.(answer)
		endQuerySpan(span, asked, a.span, res.Err)
		if res.Err != nil {
			return nil, res.Err
		}
		noteAge(ctx, a.at)
		return a.data, nil
	case <-ctx.Done():
		endQuerySpan(span, true, trace.SpanContext{}, ctx.Err())
		return nil, ctx.Err()
	}
}

// sameInstantSameText 起止时刻统一写法：页面与结论接口写同一个时刻的方式不同（带不带毫秒、时区），不统一就成了两条查询
func sameInstantSameText(params map[string]any) map[string]any {
	for _, k := range []string{"start_time", "end_time"} {
		if s, ok := params[k].(string); ok {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				params[k] = t.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	return params
}

// RunInto 同 Run，结果解析进 out
func (r *Runner) RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error {
	raw, err := r.Run(ctx, clusterID, action, q, ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析 Station 的结果（%s）: %w", action, err)
	}
	return nil
}

func (r *Runner) cached(key string) (answer, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.cache[key]
	if !ok || r.now().After(e.expiresAt) {
		return answer{}, false
	}
	return e.answer, true
}

// store 满了先清掉过期的，还满就整个清空（缓存只为挡住短时间内的重复查询）
func (r *Runner) store(key string, a answer, ttl time.Duration) {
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
	r.cache[key] = cacheEntry{answer: a, expiresAt: now.Add(ttl)}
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
