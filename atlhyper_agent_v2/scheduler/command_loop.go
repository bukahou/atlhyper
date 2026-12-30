// command_loop.go 指令的轮询、执行与结果回报；只读指令另有通道，见 read_lane.go。

package scheduler

import (
	"context"
	"errors"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/command"
)

// defaultReportBackoff 回报重试：最多 4 次，间隔 0.5s → 1s → 2s
var defaultReportBackoff = wait.Backoff{Duration: 500 * time.Millisecond, Factor: 2, Jitter: 0.1, Steps: 4}

// =============================================================================
// 指令轮询循环
// =============================================================================

// runCommandLoop 指令轮询循环
//
// 每个 topic 独立运行一个循环，互不阻塞。
// 工作流程:
//  1. 长轮询获取 Master 指令 (超时 60s)；只读指令另有通道在取时（见 read_lane.go）只取会改集群的
//  2. 执行，做完并回报了再取下一条：会改集群的指令一条一条、先后不变
//  3. 有指令时立即再 poll（排空队列），无指令时等待间隔
func (s *Scheduler) runCommandLoop(topic string) {
	defer s.wg.Done()
	lane := newReadLane(topic)
	retry := newPollRetry(s.config.CommandPollInterval)
	for s.ctx.Err() == nil {
		s.keepReadLane(lane)
		poll := s.masterGw.PollCommands
		if lane.open.Load() {
			poll = s.masterGw.PollWrites
		}
		ok, pollErr := s.pollAndExecuteCommands(topic, poll)
		if ok {
			retry.reset()
			continue // 有指令，立即再 poll（排空队列）
		}
		if !retry.wait(s.ctx, topic, pollErr) {
			return
		}
	}
}

// pollRetry 取指令失败后的等待与记录
type pollRetry struct {
	interval, backoff time.Duration
	fails             int
	lastWarn          time.Time
}

// maxPollBackoff 连续取不到时最多隔多久再试。主控换版时停十几秒到一分钟：隔得久了，它起来之后页面上经 Station 的查询还要再等这么久
const maxPollBackoff = 5 * time.Second

func newPollRetry(interval time.Duration) *pollRetry {
	return &pollRetry{interval: interval, backoff: interval}
}

func (r *pollRetry) reset() { r.backoff, r.fails = r.interval, 0 }

// wait 这一轮没有指令（err 为 nil）或没取到：隔一会儿再试，连续失败时越隔越久；ctx 取消时返回 false
func (r *pollRetry) wait(ctx context.Context, topic string, err error) bool {
	if err != nil {
		r.fails++
		// 首次失败 + 之后每 30s 打一次 WARN，避免刷屏。
		// 身份被拒也只记录并继续重试、不退出：令牌在 Master 侧补签或登记后即可自行恢复。
		// 协议版本被拒由网关统一记、统一暂停
		if !gateway.IsProtocolRejection(err) && (r.fails == 1 || time.Since(r.lastWarn) >= 30*time.Second) {
			log.Warn(masterFailureMessage("拉取指令失败，等待重试", err), "topic", topic, "consecutiveFails", r.fails, "err", err)
			r.lastWarn = time.Now()
		}
		// 指数退避: 100ms → 200ms → 400ms → ... → 5s
		r.backoff = min(r.backoff*2, maxPollBackoff)
	} else {
		if r.fails > 0 {
			log.Info("指令轮询恢复", "topic", topic, "previousFails", r.fails)
		}
		r.reset()
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(r.backoff):
		return true
	}
}

// pollAndExecuteCommands 用 poll 取一次指令并执行。
// 返回 (hasCommands, pollErr)；pollErr 非 nil 表示这一轮没能从 Master 拉到指令，由调用方限频记录并退避
func (s *Scheduler) pollAndExecuteCommands(topic string, poll func(context.Context, string) ([]command.Command, error)) (bool, error) {
	// 三个阶段各用各的时间预算：长轮询可能等到快超时才拿到指令，
	// 执行与回报不能只剩它用剩下的那点时间。
	pollCtx, cancelPoll := context.WithTimeout(s.ctx, s.config.CommandPollTimeout)
	commands, err := poll(pollCtx, topic)
	cancelPoll()
	if err != nil {
		return false, err
	}
	for i := range commands {
		s.executeAndReport(&commands[i])
	}
	return len(commands) > 0, nil
}

// executeAndReport 执行一条指令并回报结果
func (s *Scheduler) executeAndReport(cmd *command.Command) {
	start := time.Now()
	execCtx, cancelExec := context.WithTimeout(s.ctx, durationOr(s.config.CommandExecTimeout, defaultCommandExecTimeout))
	result := s.commandSvc.Execute(execCtx, cmd)
	cancelExec()
	s.report(cmd, result, time.Since(start))
}

// report 回报结果并记一条执行记录
func (s *Scheduler) report(cmd *command.Command, result *command.Result, elapsed time.Duration) {
	// 构建可读的 action 标识
	action := cmd.Action
	if sub, ok := cmd.Params["sub_action"].(string); ok && sub != "" {
		action += "/" + sub
	}

	// 执行记录带上指令 ID、来源、下发者与目标：出了事能对上主控的指令历史与审计
	record := []any{
		"command", cmd.ID, "action", action, "source", cmd.Source, "createdBy", cmd.CreatedBy,
		"elapsed", elapsed.Round(time.Millisecond),
	}
	if target := commandTarget(cmd); target != "" {
		record = append(record, "target", target)
	}
	// 上报结果（独立预算：执行超时后也要能报回去；失败按退避重试，写指令的仍没报成就留着）
	if err := s.reportResult(result); err != nil && s.keepUnreported(cmd, result, err) {
		log.Warn(masterFailureMessage("指令结果没报成，留着稍后再报（不会重新执行）", err), append(record, "err", err)...)
	} else if err != nil {
		log.Error(masterFailureMessage("指令结果回报失败", err), append(record, "err", err)...)
	} else if result.Code == command.CodeNotConfigured {
		log.Debug("指令要的数据源没有接，没有执行", append(record, "error", result.Error)...) // 没有装遥测的集群：主控定时的检测每分钟都会问到
	} else if !result.Success {
		log.Warn("指令执行失败", append(record, "error", result.Error)...)
	} else {
		log.Info("指令完成", record...)
	}
}

// reportResult 回报指令结果：每次尝试有自己的超时，网络类失败按退避重试；
// 身份或协议版本被拒、Master 明说不会收的不重试（重试也不会好）。Master 按指令 ID 落结果，重复回报是幂等的
func (s *Scheduler) reportResult(result *command.Result) error {
	backoff := s.reportBackoff
	if backoff.Steps == 0 {
		backoff = defaultReportBackoff
	}
	retriable := func(err error) bool {
		return s.ctx.Err() == nil && !errors.Is(err, gateway.ErrMasterRejectedIdentity) && !gateway.IsProtocolRejection(err) &&
			!gateway.ResultRefusedForGood(err)
	}
	// 看最后一次的结果，不看 OnError 回的：client-go 0.35 起，不重试的那个错是 context 取消或超时的话它回 nil，
	// 停机时打断的回报就成了「报成了」，结果不会留着再报
	var last error
	_ = retry.OnError(backoff, retriable, func() error {
		last = s.reportOnce(s.ctx, result)
		return last
	})
	return last
}

// reportOnce 回报一次，有自己的超时
func (s *Scheduler) reportOnce(ctx context.Context, result *command.Result) error {
	reportCtx, cancel := context.WithTimeout(ctx, durationOr(s.config.CommandReportTimeout, defaultCommandReportTimeout))
	defer cancel()
	return s.masterGw.ReportResult(reportCtx, result)
}

// 指令执行 / 回报超时的兜底值（配置未给出时使用）
const (
	defaultCommandExecTimeout   = 60 * time.Second
	defaultCommandReportTimeout = 10 * time.Second
)

// commandTarget 指令目标的可读写法（Kind 命名空间/名称）；查询类指令没有目标，返回空
func commandTarget(cmd *command.Command) string {
	if cmd.Name == "" {
		return ""
	}
	target := cmd.Name
	if cmd.Namespace != "" {
		target = cmd.Namespace + "/" + target
	}
	if cmd.Kind != "" {
		target = cmd.Kind + " " + target
	}
	return target
}
