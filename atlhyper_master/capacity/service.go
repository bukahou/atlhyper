package capacity

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("Capacity")

// 结果的种类（capacity_results.kind）与整个集群那一行的键
const (
	kindForecast    = "forecast"
	kindRightsizing = "rightsizing"
	rightsizingKey  = "all"
)

const (
	// staleDays 对象这么多天没有新数据（PVC 删了、节点下了）就删掉它的预测
	staleDays = 7
	// dailySince 每次取最近 8 天每天的最大值（ClickHouse 只留 7 天，多一天把跨零点的那天取全）
	dailySince = 8 * 24 * time.Hour
	// manualReuse 手动重算时，同一集群经 Agent 取到的每天最大值在这段时间里重复用（限流：每个集群每分钟最多查一次 ClickHouse）
	manualReuse = time.Minute
)

// Config 运行参数
type Config struct {
	Params       model.CapacityParams
	RefreshEvery time.Duration // 多久算一次；0 = 6 小时
	StartDelay   time.Duration // 启动后多久算第一次（等 Agent 连上、快照到齐）；0 = 1 分钟
	CmdTimeout   time.Duration // 经 Agent 的一次查询的上限；0 = 60 秒
}

// Service Capacity 的实现，也负责定时计算
type Service struct {
	repo     database.CapacityResultRepository
	cmds     CommandRunner
	snaps    SnapshotReader
	clusters ClusterLister
	plans    PlanProposer
	near     NearLimitSource
	machines MachineRegistry // 见 SetMachines
	disks    diskBook        // 各块盘的预测
	earlier  EarlierDays     // 见 SetEarlierDays
	cfg      Config
	now      func() time.Time
	// manual 手动重算一项时经 Agent 查询：短缓存 + 合并同时到达的相同查询
	manual *agentquery.Runner

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewCapacityService 创建容量服务；plans 为 nil 时不能生成方案，near 为 nil 时没有贴着上限的容器那一块
func NewCapacityService(repo database.CapacityResultRepository, cmds CommandRunner, snaps SnapshotReader, clusters ClusterLister, plans PlanProposer, near NearLimitSource, cfg Config) *Service {
	if cfg.RefreshEvery <= 0 {
		cfg.RefreshEvery = 6 * time.Hour
	}
	if cfg.StartDelay <= 0 {
		cfg.StartDelay = time.Minute
	}
	if cfg.CmdTimeout <= 0 {
		cfg.CmdTimeout = 60 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{repo: repo, cmds: cmds, snaps: snaps, clusters: clusters, plans: plans, near: near, cfg: cfg, now: time.Now, ctx: ctx, cancel: cancel,
		manual: agentquery.NewAgentQueryRunner(cmds)}
}

// today 今天的零点（UTC）
func (s *Service) today() time.Time {
	now := s.now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// Start 启动后等一会儿算第一次，之后每 RefreshEvery 算一次
func (s *Service) Start() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		wait := time.NewTimer(s.cfg.StartDelay)
		defer wait.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-wait.C:
		}
		s.refreshAll()
		t := time.NewTicker(s.cfg.RefreshEvery)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.refreshAll()
			}
		}
	}()
	log.Info("容量计算已启动", "every", s.cfg.RefreshEvery.String())
}

// Stop 停止计算并等这一轮结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

var _ Capacity = (*Service)(nil)
