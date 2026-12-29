package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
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

	// PlatformCheckInterval 集群底层的检查：多久查一轮
	PlatformCheckInterval time.Duration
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
	probeSvc    service.ProbeService         // 可选，nil = 不探测
	platformSvc service.PlatformCheckService // 可选，nil = 不查集群底层
	// 可选，nil = 不接不在 K8s 里的机器
	machineSvc service.MachineIntakeService
	machineGw  gateway.MachineBatchGateway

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

// SetPlatformCheckService 接上集群底层的检查（须在 Start 之前调用）
func (s *Scheduler) SetPlatformCheckService(svc service.PlatformCheckService) { s.platformSvc = svc }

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
	if s.platformSvc != nil {
		s.wg.Add(1)
		go s.runPlatformLoop() // 集群底层的检查
	}
	if s.machineSvc != nil {
		s.wg.Add(1)
		go s.runMachineLoop() // 不在 K8s 里的机器送来的数据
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
		return action + "：Master 拒绝了本 Station 的身份（认证问题，不是网络故障）"
	}
	return action
}
