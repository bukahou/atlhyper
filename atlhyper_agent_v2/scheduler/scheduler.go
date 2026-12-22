package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("Scheduler")

// Config 调度器配置
type Config struct {
	// SnapshotInterval 快照采集间隔
	// 每隔此时间采集一次集群资源并推送给 Master
	SnapshotInterval time.Duration

	// CommandPollInterval 指令轮询间隔
	// 长轮询返回后等待此时间再次轮询
	CommandPollInterval time.Duration

	// HeartbeatInterval 心跳间隔
	// 每隔此时间向 Master 发送心跳
	HeartbeatInterval time.Duration

	// SnapshotTimeout 快照采集操作超时
	SnapshotTimeout time.Duration

	// SnapshotPushTimeout 快照推送操作超时
	// 独立于 SnapshotTimeout，避免 Collect 慢耗尽 ctx 预算后连累 Push
	SnapshotPushTimeout time.Duration

	// CommandPollTimeout 指令轮询操作超时
	CommandPollTimeout time.Duration

	// CommandExecTimeout 单条指令的执行超时
	// 独立于 CommandPollTimeout：长轮询等了多久，不影响指令能执行多久
	CommandExecTimeout time.Duration

	// CommandReportTimeout 指令结果回报超时
	// 独立于执行超时：执行超时后仍要能把结果报回去
	CommandReportTimeout time.Duration

	// HeartbeatTimeout 心跳操作超时
	HeartbeatTimeout time.Duration

	// ProbeInterval 外部探测：多久看一次哪些域名到时间了
	ProbeInterval time.Duration
	// ProbeConfigInterval 外部探测：多久重读一次路由与 Master 上的配置
	ProbeConfigInterval time.Duration
}

// Scheduler 调度器
//
// 管理 Agent 各项后台任务的生命周期:
//   - 快照采集循环 - 定时采集集群资源（含 SLO 数据），推送给 Master
//   - 指令轮询循环 - 长轮询获取 Master 指令，执行后上报结果
//   - 心跳循环 - 定时向 Master 发送心跳，维持连接状态
type Scheduler struct {
	config Config

	// 依赖的服务
	snapshotSvc service.SnapshotService
	commandSvc  service.CommandService
	masterGw    gateway.MasterGateway
	probeSvc    service.ProbeService // 可选，nil = 不探测

	// 生命周期控制
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// 状态追踪（用于变化检测）
	lastPodCount        int
	lastNodeCount       int
	lastDeploymentCount int

	// 存活判断：启动时刻与最近一轮快照循环完成的时刻（UnixNano）
	startedAt    atomic.Int64
	lastLoopDone atomic.Int64
	lastPushOK   atomic.Int64

	// outbox 当场没报成的写指令结果，留着按退避重报
	outbox resultOutbox

	// reportBackoff 指令结果回报的重试节奏（零值用 defaultReportBackoff）
	reportBackoff wait.Backoff
}

// defaultReportBackoff 回报重试：最多 4 次，间隔 0.5s → 1s → 2s
var defaultReportBackoff = wait.Backoff{Duration: 500 * time.Millisecond, Factor: 2, Jitter: 0.1, Steps: 4}

// New 创建调度器
//
// 参数:
//   - config: 调度器配置
//   - snapshotSvc: 快照服务，用于采集集群资源（含 SLO 数据）
//   - commandSvc: 指令服务，用于执行 Master 下发的指令
//   - masterGw: Master 网关，用于与 Master 通信
func New(
	config Config,
	snapshotSvc service.SnapshotService,
	commandSvc service.CommandService,
	masterGw gateway.MasterGateway,
) *Scheduler {
	return &Scheduler{
		config:      config,
		snapshotSvc: snapshotSvc,
		commandSvc:  commandSvc,
		masterGw:    masterGw,
	}
}

// SetProbeService 接上外部探测（须在 Start 之前调用）
func (s *Scheduler) SetProbeService(svc service.ProbeService) { s.probeSvc = svc }

// Start 启动调度器
func (s *Scheduler) Start(ctx context.Context) error {
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.startedAt.Store(time.Now().UnixNano())

	// 启动后台任务: 快照 + OTel 刷新 + ops轮询 + ai轮询 + 心跳 + 没报成的结果重报
	s.wg.Add(6)
	go s.runOutboxLoop()
	go s.runSnapshotLoop()                   // K8s 快照采集与推送（附上最近一次的 OTel 概览）
	go s.runOTelLoop()                       // OTel 概览刷新（ClickHouse 查询，慢也不拖住快照）
	go s.runCommandLoop(agentproto.TopicOps) // 系统操作指令轮询（只读指令的通道由它开）
	go s.runCommandLoop(agentproto.TopicAI)  // AI 查询指令轮询
	go s.runHeartbeatLoop()                  // 心跳
	if s.probeSvc != nil {
		s.wg.Add(1)
		go s.runProbeLoop() // 外部探测
	}

	log.Info("调度器已启动")
	return nil
}

// Stop 停止调度器
func (s *Scheduler) Stop() error {
	if s.cancel != nil {
		s.cancel() // 通知所有 goroutine 停止
	}
	s.wg.Wait() // 等待所有 goroutine 退出
	s.flushOutbox()
	if s.probeSvc != nil {
		if err := s.probeSvc.Close(context.Background()); err != nil {
			log.Warn("关闭外部探测的导出连接失败", "err", err)
		}
	}
	log.Info("调度器已停止")
	return nil
}

// runProbeLoop 外部探测：每 ProbeConfigInterval 重读目标，每 ProbeInterval 打到时间的域名。
// 一轮探测受调度器的取消约束，不另起 context
// probeRefreshTimeout 刷新探测目标（读路由、向 Master 拉配置）一次的上限
const probeRefreshTimeout = 30 * time.Second

// refreshProbeTargets 刷新探测目标，受调度器取消与 probeRefreshTimeout 约束：卡住的请求不会让探测循环停在这里
func (s *Scheduler) refreshProbeTargets() {
	ctx, cancel := context.WithTimeout(s.ctx, probeRefreshTimeout)
	defer cancel()
	s.probeSvc.RefreshTargets(ctx)
}

func (s *Scheduler) runProbeLoop() {
	defer s.wg.Done()

	probeTicker := time.NewTicker(s.config.ProbeInterval)
	defer probeTicker.Stop()
	configTicker := time.NewTicker(s.config.ProbeConfigInterval)
	defer configTicker.Stop()

	s.refreshProbeTargets()
	s.probeSvc.ProbeDue(s.ctx, time.Now())
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-configTicker.C:
			s.refreshProbeTargets()
		case now := <-probeTicker.C:
			s.probeSvc.ProbeDue(s.ctx, now)
		}
	}
}

// =============================================================================
// 快照采集循环
// =============================================================================

// runSnapshotLoop 快照采集循环
//
// 工作流程:
//  1. 启动时立即采集一次
//  2. 之后每隔 SnapshotInterval 采集一次
//  3. 采集失败只记录日志，不中断循环
func (s *Scheduler) runSnapshotLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.SnapshotInterval)
	defer ticker.Stop()

	// 立即执行一次
	s.collectAndPushSnapshot()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.collectAndPushSnapshot()
		}
	}
}

// runOTelLoop OTel 概览刷新循环：与快照循环同节奏，ctx 随调度器取消
func (s *Scheduler) runOTelLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.SnapshotInterval)
	defer ticker.Stop()

	s.snapshotSvc.RefreshOTel(s.ctx)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.snapshotSvc.RefreshOTel(s.ctx)
		}
	}
}

// maxLoopSilence 快照循环多久没完成一轮就判为不存活：三个间隔加上采集与推送的超时
func (s *Scheduler) maxLoopSilence() time.Duration {
	return 3*s.config.SnapshotInterval + s.config.SnapshotTimeout + s.config.SnapshotPushTimeout
}

// Alive 快照循环是否还在转（存活探针用）：最近一轮（不论成败）在上限内完成；
// 还没完成过第一轮时从启动算起。与 Master 通不通无关 —— 重启 Agent 治不了 Master 的问题
func (s *Scheduler) Alive(now time.Time) bool {
	last := s.lastLoopDone.Load()
	if last == 0 {
		last = s.startedAt.Load()
	}
	return now.Sub(time.Unix(0, last)) <= s.maxLoopSilence()
}

// LastPushOK 最近一次快照推送成功的时刻（零值 = 还没成功过）
func (s *Scheduler) LastPushOK() time.Time {
	if v := s.lastPushOK.Load(); v != 0 {
		return time.Unix(0, v)
	}
	return time.Time{}
}

// collectAndPushSnapshot 采集并推送快照
//
// Collect 和 Push 使用独立 ctx，互不干扰：
//   - Collect ctx 超时只影响采集本身
//   - Push ctx 拥有全新的超时预算，即使 Collect 耗时较长也能正常发送
func (s *Scheduler) collectAndPushSnapshot() {
	defer func() { s.lastLoopDone.Store(time.Now().UnixNano()) }()

	// 采集快照（独立超时）
	collectCtx, cancelCollect := context.WithTimeout(s.ctx, s.config.SnapshotTimeout)
	snapshot, err := s.snapshotSvc.Collect(collectCtx)
	cancelCollect()
	if err != nil {
		log.Error("采集快照失败", "err", err)
		return
	}

	// 推送到 Master（独立超时，不受 Collect 耗时影响）
	pushCtx, cancelPush := context.WithTimeout(s.ctx, s.config.SnapshotPushTimeout)
	defer cancelPush()
	if err := s.masterGw.PushSnapshot(pushCtx, snapshot); err != nil {
		if !gateway.IsProtocolRejection(err) { // 协议版本被拒由网关统一记、统一暂停
			log.Error(masterFailureMessage("推送快照失败", err), "err", err)
		}
		return
	}
	s.lastPushOK.Store(time.Now().UnixNano())

	// 检测资源数量变化
	podCount := len(snapshot.Pods)
	nodeCount := len(snapshot.Nodes)
	deploymentCount := len(snapshot.Deployments)

	if podCount != s.lastPodCount || nodeCount != s.lastNodeCount || deploymentCount != s.lastDeploymentCount {
		// 资源数量变化，输出 INFO 日志
		log.Info("快照已推送（资源变化）",
			"pods", podCount,
			"nodes", nodeCount,
			"deployments", deploymentCount,
		)
		s.lastPodCount = podCount
		s.lastNodeCount = nodeCount
		s.lastDeploymentCount = deploymentCount
	} else {
		// 无变化，输出 DEBUG 日志
		log.Debug("快照已推送",
			"pods", podCount,
			"nodes", nodeCount,
			"deployments", deploymentCount,
		)
	}
}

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

// maxPollBackoff 连续取不到时最多隔多久再试
const maxPollBackoff = 30 * time.Second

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
		// 指数退避: 100ms → 200ms → 400ms → ... → 30s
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
	return retry.OnError(backoff, retriable, func() error { return s.reportOnce(s.ctx, result) })
}

// reportOnce 回报一次，有自己的超时
func (s *Scheduler) reportOnce(ctx context.Context, result *command.Result) error {
	reportCtx, cancel := context.WithTimeout(ctx, durationOr(s.config.CommandReportTimeout, defaultCommandReportTimeout))
	defer cancel()
	return s.masterGw.ReportResult(reportCtx, result)
}

// =============================================================================
// 心跳循环
// =============================================================================

// runHeartbeatLoop 心跳循环
//
// 定时向 Master 发送心跳，让 Master 知道 Agent 存活
func (s *Scheduler) runHeartbeatLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.ctx, s.config.HeartbeatTimeout)
			if err := s.masterGw.Heartbeat(ctx); err != nil && !gateway.IsProtocolRejection(err) {
				log.Warn(masterFailureMessage("心跳发送失败", err), "err", err)
			}
			cancel()
		}
	}
}

// 指令执行 / 回报超时的兜底值（配置未给出时使用）
const (
	defaultCommandExecTimeout   = 60 * time.Second
	defaultCommandReportTimeout = 10 * time.Second
)

func durationOr(configured, fallback time.Duration) time.Duration {
	if configured > 0 {
		return configured
	}
	return fallback
}

// masterFailureMessage 给「与 Master 通信失败」配日志文案。
//
// 身份被拒（401 / 403）与网络故障的处理办法完全不同：前者要去检查令牌与集群登记，
// 后者等网络恢复即可。文案里直接点明，排查时不必去读错误详情。
func masterFailureMessage(action string, err error) string {
	if errors.Is(err, gateway.ErrMasterRejectedIdentity) {
		return action + "：Master 拒绝了本 Agent 的身份（认证问题，不是网络故障）"
	}
	return action
}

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
