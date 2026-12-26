// atlhyper_master_v2/aiops/core/factory.go
// AIOps 引擎工厂函数
package core

import (
	"slices"
	"time"

	"go.opentelemetry.io/otel/metric"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/aiops/correlator"
	"AtlHyper/atlhyper_master_v2/aiops/expected"
	"AtlHyper/atlhyper_master_v2/aiops/impact"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/k8sevents"
	"AtlHyper/atlhyper_master_v2/aiops/memoryfill"
	"AtlHyper/atlhyper_master_v2/aiops/nodedown"
	"AtlHyper/atlhyper_master_v2/aiops/risk"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/detector"
	"AtlHyper/atlhyper_master_v2/platformhealth"
	"AtlHyper/atlhyper_master_v2/telemetrygap"
	"AtlHyper/model_v3/testtools"
)

// EngineConfig AIOps 引擎配置
type EngineConfig struct {
	Store        datahub.Store
	GraphRepo    database.AIOpsGraphRepository
	BaselineRepo database.AIOpsBaselineRepository
	IncidentRepo database.AIOpsIncidentRepository
	SLORepo      database.SLORepository
	// NewUsuals 「持续变差」里被人认作新的平时的几项；nil = 不能认
	NewUsuals database.NewUsualRepository
	// MemoryTrends 各容器的内存走势落在哪里；nil = 不落库，主控重启后从头看起
	MemoryTrends database.MemoryTrendRepository
	// RiskHistoryRepo 集群风险分的历史；为 nil 时不记
	RiskHistoryRepo database.AIOpsRiskHistoryRepository
	FlushInterval   time.Duration
	// Detectors 自带检测的开关（和平时比、容器出问题）；nil = 全开
	Detectors detector.Gate
	// NodeReboots 变更记录器比出来的节点重启（节点不就绪或重启当根因）；nil = 只看节点的 Ready 条件
	NodeReboots NodeReboots
	// Platform 集群底层的判断（节点之间、磁盘写入、etcd、DNS）；nil = 不看
	Platform platformhealth.Watcher
	// Releases 变更记录里工作负载的发布（同一次发布带出的几起归成一组）；nil = 不按发布归组
	Releases Releases
	// Expected 判断一起中断是不是计划内的；先封锁再下线的节点由引擎自己判，总是在内
	Expected expected.Judges
	// Telemetry 监控数据断没断的判断（通知模块读同一份）；nil = 不判
	Telemetry *telemetrygap.Memory
	// TestTools 测试工具名单：来源命中名单前缀的 K8s 事件不记进事件（与 K8s 事件落库同一份）；空 = 都记
	TestTools testtools.List
	// RecurrenceJournal 复发日志（主库旁边另一个 SQLite 文件）：复发写进主库之前先记下，停机时没写成的下次启动补写；nil = 不记
	RecurrenceJournal database.RecurrenceJournal
	// Meter 事件写入积压、丢弃与复发补写的指标发到这里；nil = 只记日志
	Meter metric.Meter
	// Now 检测、状态机与归并用的时钟；nil = time.Now（测试用它让持续时间走完）
	Now func() time.Time
}

// NewEngine 创建 AIOps 引擎
func NewEngine(cfg EngineConfig) aiops.Engine {
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = 5 * time.Minute
	}

	incStore := incident.NewStore(cfg.IncidentRepo).WithRecurrenceJournal(cfg.RecurrenceJournal)
	if cfg.Meter != nil {
		incStore.ExportMetrics(cfg.Meter)
	}

	nodeDowns := nodedown.NewTracker()
	e := &engine{
		store:         cfg.Store,
		corr:          correlator.NewCorrelator(),
		stateManager:  baseline.NewStateManager(cfg.BaselineRepo),
		scorer:        risk.NewScorer(nil),
		incidentStore: incStore,
		graphRepo:     cfg.GraphRepo,
		sloRepo:       cfg.SLORepo,
		riskRepo:      cfg.RiskHistoryRepo,
		detectors:     cfg.Detectors,
		newUsuals:     newUsuals{repo: cfg.NewUsuals},
		memory:        memoryTrends{tracker: memoryfill.NewTracker(), repo: cfg.MemoryTrends},
		anomalyCache:  make(map[string][]*aiops.AnomalyResult),
		coGroups:      cogroup.NewTracker(),
		blames:        newDependencyBlames(),
		impacts:       impact.NewTracker(),
		k8sEvents:     k8sevents.NewTracker(),
		testTools:     cfg.TestTools,
		nodeDowns:     nodeDowns,
		telemetry:     cfg.Telemetry,
		crashes:       baseline.NewCrashMemory(),
		reboots:       cfg.NodeReboots,
		platform:      cfg.Platform,
		releases:      cfg.Releases,
		expected:      expectedIncidents{judge: append(slices.Clone(cfg.Expected), expected.NewCordonJudge(nodeDowns))},
		flushInterval: cfg.FlushInterval,
	}

	// 已挂到因果源头下的事件不归进「同时 / 先后出同样的事」的组
	e.coGroups.SetExclude(e.links.hasCausalRoot)

	// 创建状态机，它的变化经 smTransitions 接进引擎；事件号由事件存储一侧分配
	e.sm = statemachine.NewStateMachine(smTransitions{e}, incident.NewIncidentID)
	e.sm.SetExpected(e.ExpectedState, e.expectDetected)
	if cfg.Now != nil {
		e.now = cfg.Now
		e.sm.SetClock(cfg.Now)
	}

	return e
}
