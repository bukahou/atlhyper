// atlhyper_master_v2/agentsdk/server.go
// AgentSDK HTTP Server
// 负责接收 Agent 的请求（快照、心跳、执行结果）和下发指令
// 数据处理通过 Processor 层，不直接访问 DataHub
package agentsdk

import (
	"AtlHyper/atlhyper_master/self/telemetry"
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/httpserve"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/probe"
)

var log = logger.Module("AgentSDK")

// Server AgentSDK HTTP Server
type Server struct {
	port      int
	timeout   time.Duration
	bus       mq.Consumer
	processor processor.Processor
	cmdRepo   database.CommandHistoryRepository
	gate      DeliveryGate
	// noteReceipt 方案已有结论之后才到的回执怎么补记
	noteReceipt database.PlanReceiptRule
	cmdTTL      time.Duration // 指令有效期，0 表示用默认值
	parallel    ParallelReads // 只读指令同时跑几条
	httpServer  *http.Server

	authMode         AuthMode
	clusters         ClusterDirectory
	warnings         *warnLimiter
	authStatus       *AuthStatusTracker
	maxSnapshotBytes int64 // 快照压缩前后的大小上限
	probeTargets     ProbeTargetSource
	protocolStatus   *ProtocolStatusTracker
	minProtocol      int               // 接受的最低代理协议版本；0 用 MinAgentProtocol
	machines         machines.Handover // 不在 K8s 里的机器送来的；nil = 没有接上

	// draining 开始停止了：等着下一条指令的长轮询当场空手回去，停止不用等它们
	draining   context.Context
	startDrain context.CancelFunc

	// 执行结果写不进历史时的后台重试：随 Stop 结束；unstored 是还没存下的结论
	unstored           unstoredResults
	life               context.Context
	stopLife           context.CancelFunc
	persistRetries     sync.WaitGroup
	persistRetryDelays []time.Duration // 为空用 defaultPersistRetryDelays
}

// ProbeTargetSource 外部探测的配置（probes.Service 满足）
type ProbeTargetSource interface {
	Targets(ctx context.Context, clusterID string) ([]probe.Target, error)
}

const (
	// defaultMaxSnapshotBytes 快照大小上限的默认值
	defaultMaxSnapshotBytes = 256 << 20
	// unauthenticatedWarnWindow 同一集群同一原因的「未认证」告警最短间隔
	unauthenticatedWarnWindow = time.Minute
)

// Config Server 配置
type Config struct {
	Port           int
	CommandTimeout time.Duration
	Bus            mq.Consumer
	// Parallel 只读指令最多同时跑几条
	Parallel  ParallelReads
	Processor processor.Processor
	CmdRepo   database.CommandHistoryRepository
	// Gate 会改集群的指令交给 Agent 之前再核对一次（可选；nil = 不核对）
	Gate DeliveryGate
	// NoteReceipt 方案已有结论之后才到的回执要不要补记进方案与事件时间线（可选；nil = 只记指令历史）
	NoteReceipt database.PlanReceiptRule

	// AuthMode 认证模式；空值按 enforce（见 authModeOrEnforce），关闭必须显式给 off
	AuthMode AuthMode
	// Clusters 集群注册表；AuthMode 不是 off 时必须提供
	Clusters ClusterDirectory
	// AuthStatus 记录各集群是否已带令牌（可选，供管理页显示）
	AuthStatus *AuthStatusTracker
	// MaxSnapshotBytes 快照大小上限；0 表示用默认值
	MaxSnapshotBytes int64
	// ProbeTargets 外部探测的配置（可选；nil 时 Agent 拉到空列表，全部用默认值）
	ProbeTargets ProbeTargetSource
	// ProtocolStatus 记录各集群代理的协议版本与被拒情况（可选，供管理页显示）
	ProtocolStatus *ProtocolStatusTracker
	// Machines 不在 K8s 里的机器送来的数据，等 Station 来取（可选；nil 时回 404，与旧版一样）
	Machines machines.Handover
}

// NewServer 创建 Server
func NewServer(cfg Config) *Server {
	maxSnapshotBytes := cfg.MaxSnapshotBytes
	if maxSnapshotBytes <= 0 {
		maxSnapshotBytes = defaultMaxSnapshotBytes
	}
	life, stopLife := context.WithCancel(context.Background())
	draining, startDrain := context.WithCancel(context.Background())
	return &Server{
		draining:         draining,
		startDrain:       startDrain,
		life:             life,
		stopLife:         stopLife,
		port:             cfg.Port,
		timeout:          cfg.CommandTimeout,
		bus:              cfg.Bus,
		processor:        cfg.Processor,
		cmdRepo:          cfg.CmdRepo,
		parallel:         cfg.Parallel,
		gate:             cfg.Gate,
		noteReceipt:      cfg.NoteReceipt,
		authMode:         authModeOrEnforce(cfg.AuthMode),
		clusters:         cfg.Clusters,
		warnings:         newWarnLimiter(unauthenticatedWarnWindow, time.Now),
		authStatus:       cfg.AuthStatus,
		maxSnapshotBytes: maxSnapshotBytes,
		probeTargets:     cfg.ProbeTargets,
		protocolStatus:   cfg.ProtocolStatus,
		machines:         cfg.Machines,
	}
}

// untracedAgentPaths Agent 通道不记段的路径：心跳（每 15 秒一次、没有信息量）、取指令与取机器的数据（长轮询，一次最长一分钟，
// 记成段会让延迟统计只剩它）、它的回执（每批一次）、健康检查。快照、指令结果、探测配置照记
var untracedAgentPaths = []string{"/agent/heartbeat", "/agent/commands", agentproto.PathMachineBatches, agentproto.PathMachineReceipts, "/health"}

// routes 注册全部入口。Agent 通道都先经过认证、再核对协议版本；健康检查不需要令牌。收请求一侧的段见 telemetry.HTTPServer
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	handle := func(path string, h http.HandlerFunc) { mux.HandleFunc(path, telemetry.Route(path, h)) }
	handle("/agent/snapshot", s.authenticateAgent(s.requireProtocol(s.handleSnapshot)))
	handle("/agent/heartbeat", s.authenticateAgent(s.requireProtocol(s.handleHeartbeat)))
	handle("/agent/commands", s.authenticateAgent(s.requireProtocol(s.handleCommands)))
	handle("/agent/result", s.authenticateAgent(s.requireProtocol(s.handleResult)))
	handle("/agent/probe-targets", s.authenticateAgent(s.requireProtocol(s.handleProbeTargets)))
	handle(agentproto.PathMachineBatches, s.authenticateAgent(s.requireProtocol(s.handleMachineBatches)))
	handle(agentproto.PathMachineReceipts, s.authenticateAgent(s.requireProtocol(s.handleMachineReceipts)))
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
	return telemetry.HTTPServer(mux, untracedAgentPaths...)
}

// Handler 全部入口（Start 用的同一个）：测试不占端口就能按 Agent 的样子走一遍
func (s *Server) Handler() http.Handler { return s.routes() }

// Start 启动 Server
func (s *Server) Start() error {
	s.httpServer = &http.Server{
		Addr:              fmt.Sprintf(":%d", s.port),
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      s.timeout + 10*time.Second, // 长轮询需要更长的写超时
	}

	if err := httpserve.Start(s.httpServer, func(err error) { log.Error("服务器错误", "err", err) }); err != nil {
		return fmt.Errorf("启动 Station 入口: %w", err)
	}
	log.Info("启动服务器", "port", s.port, "authMode", s.authMode)
	return nil
}

// Stop 停止 Server：先让长轮询空手回去、停入口，再打断还在等下一次的结果重试
func (s *Server) Stop() error {
	var err error
	if s.startDrain != nil {
		s.startDrain()
	}
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = s.httpServer.Shutdown(ctx)
	}
	if s.stopLife != nil {
		s.stopLife()
	}
	s.persistRetries.Wait()
	return err
}
