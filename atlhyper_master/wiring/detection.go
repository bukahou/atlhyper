package wiring

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"

	"AtlHyper/atlhyper_master/changes/record"
	aiopscore "AtlHyper/atlhyper_master/detect/aiops/core"
	aiopsincident "AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/middleware/middlewaretroubles"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Detection 每收一份快照要推进一遍的：事件落库、变更记录、AIOps 引擎，与引擎顺带判出来、别处也要读的几样
type Detection struct {
	EventPersist    *persist.EventPersistService
	SLORoutes       *persist.RouteUpdater
	Detectors       *detectorswitch.SwitchService
	Changes         *record.ChangeRecorder
	RecurJournal    database.RecurrenceJournal // 打不开时为 nil
	TelemetryGaps   *telemetrygap.Memory
	Clocks          *clockdiff.Memory
	NodeAgents      *nodeagents.Memory
	PlatformTracker *platformhealth.Tracker
	Engine          aiops.Engine

	store datahub.Store
}

// DetectionConfig 造 Detection 要的。下面两项正式启动不填，只有模拟主控要换
type DetectionConfig struct {
	DB              *database.DB
	DBPath          string // 复发日志放在主库旁边
	Store           datahub.Store
	Events          persist.EventPersistConfig // 里面的测试工具名单，引擎记事件成员的 K8s 事件时也照它
	HeartbeatExpire time.Duration              // 多久没有心跳算失联

	IncidentRepo  database.AIOpsIncidentRepository // 引擎写事件用的库；nil = DB 里的那个
	FlushInterval time.Duration                    // 引擎多久把基线写一次库；0 = 引擎自己的默认
}

// NewDetection 引擎最后造：它读开关、变更记录与复发日志
func NewDetection(cfg DetectionConfig) (*Detection, error) {
	db := cfg.DB
	d := &Detection{store: cfg.Store, EventPersist: persist.NewEventPersistService(cfg.Store, db.Event, cfg.Events)}
	log.Info("事件持久化服务初始化完成")

	// SLO 路由映射更新器：只写路由映射，时序数据在 OTelSnapshot 与 ClickHouse 里
	d.SLORoutes = persist.NewRouteUpdater(db.SLO)
	log.Info("SLO 路由映射更新器初始化完成")

	// 自带检测的开关（和平时比、容器出问题、Agent 失联）
	var err error
	if d.Detectors, err = NewDetectorSwitches(context.Background(), db.NotifyDetector, cfg.HeartbeatExpire); err != nil {
		return nil, err
	}

	// 变更记录：比对前后两份快照（发布、扩缩容、改配置、任务、封锁节点、节点重启）；AIOps 引擎读它比出来的节点重启
	d.Changes = record.NewChangeRecorder(cfg.Store, db.ChangeEvents).WithCommands(db.Command).WithNodeBoots(db.NodeBoots).WithWorkloadImages(db.WorkloadImages).WithWatchStart(db.ClusterWatch)

	// 复发先记进主库旁边的复发日志，停机时没写进主库的下次启动补写
	if d.RecurJournal, err = OpenRecurrenceJournal(cfg.DBPath); err != nil {
		return nil, fmt.Errorf("failed to open recurrence journal: %w", err)
	}
	// 监控数据断没断：引擎每份快照判一次，通知模块读同一份；各集群、各台节点的时钟差多少；各台节点上的 Agent 断没断
	d.TelemetryGaps, d.Clocks, d.NodeAgents = telemetrygap.NewMemory(), clockdiff.NewMemory(), nodeagents.NewMemory()
	d.PlatformTracker = platformhealth.NewTracker() // 集群底层：引擎每份快照推进一次，页面与 AI 读最近一次的判断
	incidents := cfg.IncidentRepo
	if incidents == nil {
		incidents = db.AIOpsIncident
	}
	d.Engine = aiopscore.NewEngine(aiopscore.EngineConfig{
		RecurrenceJournal: d.RecurJournal,
		Meter:             otel.Meter(aiopsincident.MeterName),
		Detectors:         d.Detectors,
		Store:             cfg.Store,
		GraphRepo:         db.AIOpsGraph,
		BaselineRepo:      db.AIOpsBaseline,
		IncidentRepo:      incidents,
		NewUsuals:         db.NewUsuals, MemoryTrends: db.MemoryTrends,
		FlushInterval: cfg.FlushInterval,
		NodeReboots:   d.Changes, // 节点不就绪或重启当根因：重启由变更记录器按开机编号比出来
		Releases:      d.Changes,
		Platform:      d.PlatformTracker,
		Telemetry:     d.TelemetryGaps,
		Expected:      InterruptionSources(db, cfg.Store, d.Changes), // 计划内的中断（维护时段、停旧起新的发布）不当故障报
		// 事件成员的 K8s 事件：测试工具名单前缀的来源不记（与 K8s 事件落库同一份名单）
		TestTools: cfg.Events.TestTools,
	})
	log.Info("AIOps 引擎初始化完成")
	return d, nil
}

// OnSnapshot 存下一份快照之后依次推进：K8s 事件落库、SLO 路由映射、AIOps 引擎、变更记录
func (d *Detection) OnSnapshot(clusterID string) {
	if err := d.EventPersist.Sync(clusterID); err != nil {
		log.Error("事件同步失败", "cluster", clusterID, "err", err)
	}
	if err := d.SLORoutes.Sync(d.store, clusterID); err != nil {
		log.Error("SLO 路由映射更新失败", "cluster", clusterID, "err", err)
	}
	d.Engine.OnSnapshot(clusterID)
	d.Changes.OnSnapshot(clusterID)
}

// NewConditions 告警条件与走同一条路的自带检测：过线并持续够久就经引擎开事件。从哪里读数由调用的一方接着填
func (d *Detection) NewConditions(db *database.DB, probed alertcond.ProbeReader) *alertcond.Service {
	conditions := alertcond.NewConditionService(db.AlertConditions, d.Engine, d.store)
	d.Engine.SetConditionClearing(conditions)                                              // 条件与自带检测开的事件「已回落、确认中」与状态机的同一个判断（事件页、通知、自动调查）
	conditions.SetProbes(probed)                                                           // 探测条件：各域名的最新状态与回放用的分桶结果
	conditions.SetExpected(d.Engine)                                                       // 要开事件时，先问是不是计划内的中断
	conditions.SetDetectors(d.Detectors, d.store)                                          // 自带检测「从外面打不开」「证书快到期」：按路由里的域名各一条隐含的条件，开事件
	conditions.SetMiddleware(middlewaretroubles.NewWatcher(d.store, d.store, db.Settings)) // 自带检测「数据库、缓存出问题」说过什么记在设置表里
	return conditions
}

// NotifierConfig 通知模块的配置：告警来源读哪里、自带检测里只发告警的几项开没开。网址、时区、语言与断着时漏掉的由调用的一方接着填
func (d *Detection) NotifierConfig(db *database.DB, heartbeatExpire time.Duration) notify.Config {
	traces, _ := d.Engine.(source.TraceShareReader)
	enabled := func(detector model.DetectorKey) func() bool {
		return func() bool { return d.Detectors.Enabled(detector) }
	}
	return notify.Config{
		Repos:                  NotifyPipelineRepos(db, d.Engine),
		SMTP:                   db.NotifySMTP,
		Agents:                 d.store,
		HeartbeatCheckInterval: heartbeatExpire / 2,
		HeartbeatOfflineAfter:  heartbeatExpire,
		HeartbeatEnabled:       enabled(model.DetectorAgentOffline),
		Telemetry:              d.TelemetryGaps,
		Clocks:                 d.Clocks,
		TraceShare:             traces,
		TelemetryGapEnabled:    enabled(model.DetectorTelemetryGap),
		NodeAgents:             d.NodeAgents,
		NodeAgentEnabled:       enabled(model.DetectorNodeAgentGone),
		PlanWaitingEnabled:     enabled(model.DetectorPlanWaiting),
	}
}
