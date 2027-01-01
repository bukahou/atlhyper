package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// RecheckInterval 同一个集群的同一个服务名多久只能现查一次（Agent 那边按服务名查，命名空间、环境不同的同名服务一起查）
const RecheckInterval = time.Minute

// recheckTimeout 等 Agent 现查结果的上限（Agent 那边一次自查的预算是 1 分钟，一个服务远用不到）
const recheckTimeout = 30 * time.Second

// ErrRecheckTooSoon 这个服务名刚现查过，还没到下一次
var ErrRecheckTooSoon = errors.New("这个服务刚现查过")

// RecheckTooSoonError 带还要等多久（秒，向上取整）
type RecheckTooSoonError struct{ RetryAfter time.Duration }

func (e *RecheckTooSoonError) Error() string { return ErrRecheckTooSoon.Error() }

// Is 认作 ErrRecheckTooSoon
func (e *RecheckTooSoonError) Is(target error) bool { return target == ErrRecheckTooSoon }

// RecheckAgentError Agent 执行了现查但失败（只带失败类别；原始错误只进日志）
type RecheckAgentError struct{ Code string }

func (e *RecheckAgentError) Error() string { return "Station 现查失败: " + e.Code }

// CommandRunner 下发指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// Rechecker 服务详情里的「立刻重查」：经指令通道让 Agent 现查一个服务名，交回这个服务的体检。
// 限频在这里：同一集群同一服务名 RecheckInterval 内只下发一次（不论成败，挡住连点与重试放大查询）。
// 现查的结果记进 Memory：之后的快照里这个服务按现查的（带现查的时刻），直到 Agent 下一次整份自查晚于它
type Rechecker struct {
	cmds CommandRunner
	now  func() time.Time

	mu   sync.Mutex
	last map[[2]string]time.Time // （集群，服务名）→ 上次下发的时刻

	memory *Memory          // 现查的结果记进去（之后的快照读到的是现查的）；nil = 不记
	code   CodeSourceLister // 代码来源一项用；nil = 只按资源属性判
}

// WithCodeSources 代码来源一项按代码来源（codelocate）判
func (r *Rechecker) WithCodeSources(c CodeSourceLister) *Rechecker {
	r.code = c
	return r
}

// WithMemory 现查成功后把结果记进体检结果的记忆
func (r *Rechecker) WithMemory(m *Memory) *Rechecker {
	r.memory = m
	return r
}

// NewRechecker 创建立刻重查；now 为 nil 用 time.Now（测试换成固定时钟）
func NewRechecker(cmds CommandRunner, now func() time.Time) *Rechecker {
	if now == nil {
		now = time.Now
	}
	return &Rechecker{cmds: cmds, now: now, last: map[[2]string]time.Time{}}
}

// Recheck 现查一个服务（命名空间 + 服务名；env 同 ServiceView）。刚查过时返回 *RecheckTooSoonError；
// 集群不在线、等结果超时原样返回指令通道的错误；Agent 执行失败返回 *RecheckAgentError
func (r *Rechecker) Recheck(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error) {
	params := command.CheckConformanceParams{Service: name}
	if err := params.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrInvalidCommand, err)
	}
	if err := r.take(clusterID, name); err != nil {
		return nil, err
	}
	res, err := r.cmds.ExecuteCommandSync(ctx, &model.CreateCommandRequest{
		ClusterID: clusterID, Action: command.ActionCheckConformance, Params: params.ToParams(), Source: command.SourceWeb,
	}, recheckTimeout)
	if err != nil {
		return nil, err
	}
	if !res.Success {
		code := res.Code
		if !command.IsKnownResultCode(code) {
			code = command.CodeFailed
		}
		log.Warn("Station 现查接入体检失败", "cluster", clusterID, "command", res.CommandID, "code", code, logger.KeyAgentError, res.Error)
		return nil, &RecheckAgentError{Code: code}
	}
	var report apm.ConformanceReport
	if err := json.Unmarshal([]byte(res.Output), &report); err != nil {
		return nil, fmt.Errorf("解析 Station 的现查结果: %w", err)
	}
	report.Full = true
	for i := range report.Services {
		report.Services[i].CheckedAt = report.CheckedAt
	}
	if r.memory != nil {
		r.memory.NoteRecheck(clusterID, name, &report)
	}
	return ServiceView(&cluster.OTelSnapshot{Conformance: &report}, namespace, name, env, canSeeNames, LookupFrom(ctx, r.code, clusterID)), nil
}

// take 占用这个服务名这一分钟的名额；占不到时给还要等多久。顺带清掉过了间隔的记录（记录数不随时间增长）
func (r *Rechecker) take(clusterID, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	for k, at := range r.last {
		if now.Sub(at) >= RecheckInterval {
			delete(r.last, k)
		}
	}
	key := [2]string{clusterID, name}
	if at, ok := r.last[key]; ok {
		return &RecheckTooSoonError{RetryAfter: at.Add(RecheckInterval).Sub(now)}
	}
	r.last[key] = now
	return nil
}
