// snapshot_wiring.go 装配主控：收下一份快照之后做的事。

package atlhyper_master

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"

	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	aiopscore "AtlHyper/atlhyper_master/detect/aiops/core"
	aiopsincident "AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/services/servicenaming"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
)

// detectionParts 每收一份快照要推进一遍的：事件落库、变更记录、AIOps 引擎，与引擎顺带判出来、别处也要读的几样
type detectionParts struct {
	eventPersist    *persist.EventPersistService
	sloRoutes       *persist.RouteUpdater
	detectors       *detectorswitch.SwitchService
	changes         *record.ChangeRecorder
	recurJournal    database.RecurrenceJournal // 打不开时为 nil
	telemetryGaps   *telemetrygap.Memory
	clocks          *clockdiff.Memory
	nodeAgents      *nodeagents.Memory
	platformTracker *platformhealth.Tracker
	engine          aiops.Engine
}

// newDetection 引擎最后造：它读开关、变更记录与复发日志
func newDetection(cfg *config.AppConfig, data storageParts) (detectionParts, error) {
	// 初始化 EventPersistService
	eventPersist := persist.NewEventPersistService(
		data.store,
		data.db.Event,
		persist.EventPersistConfig{
			RetentionDays:   cfg.Event.RetentionDays,
			MaxCount:        cfg.Event.MaxCount,
			CleanupInterval: cfg.Event.CleanupInterval,
			TestTools:       cfg.TestTools.List(),
		},
	)
	log.Info("事件持久化服务初始化完成")

	// 初始化 SLO 路由映射更新器（仅保留路由映射写入，时序数据已迁移至 OTelSnapshot + ClickHouse）
	sloRouteUpdater := persist.NewRouteUpdater(data.db.SLO)
	log.Info("SLO 路由映射更新器初始化完成")

	// 自带检测的开关（和平时比、容器出问题、Agent 失联）
	detectors, err := wiring.NewDetectorSwitches(context.Background(), data.db.NotifyDetector, cfg.DataHub.HeartbeatExpire)
	if err != nil {
		return detectionParts{}, err
	}

	// 变更记录：比对前后两份快照（发布、扩缩容、改配置、任务、封锁节点、节点重启）；AIOps 引擎读它比出来的节点重启
	changeRecorder := record.NewChangeRecorder(data.store, data.db.ChangeEvents).WithCommands(data.db.Command).WithNodeBoots(data.db.NodeBoots).WithWorkloadImages(data.db.WorkloadImages).WithWatchStart(data.db.ClusterWatch)

	// 初始化 AIOps 引擎（复发先记进主库旁边的复发日志，停机时没写进主库的下次启动补写）；计划内的中断（维护时段、停旧起新的发布）不当故障报
	recurJournal, err := wiring.OpenRecurrenceJournal(data.dbPath)
	if err != nil {
		return detectionParts{}, fmt.Errorf("failed to open recurrence journal: %w", err)
	}
	telemetryGaps, clocks, nodeAgents := telemetrygap.NewMemory(), clockdiff.NewMemory(), newNodeAgents() // 监控数据断没断：引擎每份快照判一次，通知模块读同一份；各集群、各台节点的时钟差多少；各台节点上的 Agent 断没断
	platformTracker := platformhealth.NewTracker()                                                        // 集群底层：引擎每份快照推进一次，页面与 AI 读最近一次的判断
	aiopsEngine := aiopscore.NewEngine(aiopscore.EngineConfig{
		RecurrenceJournal: recurJournal,
		Meter:             otel.Meter(aiopsincident.MeterName),
		Detectors:         detectors,
		Store:             data.store,
		GraphRepo:         data.db.AIOpsGraph,
		BaselineRepo:      data.db.AIOpsBaseline,
		IncidentRepo:      data.db.AIOpsIncident,
		NewUsuals:         data.db.NewUsuals, MemoryTrends: data.db.MemoryTrends,
		NodeReboots: changeRecorder, // 节点不就绪或重启当根因：重启由变更记录器按开机编号比出来
		Releases:    changeRecorder,
		Platform:    platformTracker,
		Telemetry:   telemetryGaps,
		Expected:    wiring.InterruptionSources(data.db, data.store, changeRecorder),
		// 事件成员的 K8s 事件：测试工具名单前缀的来源不记（与 K8s 事件落库同一份名单）
		TestTools: cfg.TestTools.List(),
	})
	log.Info("AIOps 引擎初始化完成")

	return detectionParts{
		eventPersist: eventPersist, sloRoutes: sloRouteUpdater, detectors: detectors, changes: changeRecorder, recurJournal: recurJournal,
		telemetryGaps: telemetryGaps, clocks: clocks, nodeAgents: nodeAgents, platformTracker: platformTracker, engine: aiopsEngine,
	}, nil
}

// imageMetaRequestTimeout 读镜像仓库时每个 HTTP 请求的超时（含取匿名令牌）
const imageMetaRequestTimeout = 10 * time.Second

// intakeParts 收下快照的处理器，与写进 DataHub 之前给快照补上去的几样
type intakeParts struct {
	serviceWorkloads servicememory.Memory
	conformance      *conformance.Memory
	serviceColors    *servicenaming.Colors
	logGaps          *loggap.Memory
	imageMeta        *imagemeta.Cache
	codeRefresher    *codelocate.Refresher
	processor        processor.SnapshotProcessor
}

// newIntake 处理器最后造：它的回调按次序推进 detection 里的那几样
func newIntake(data storageParts, outside *machines.Service, detection detectionParts) intakeParts {
	// 链路服务名与 Deployment 的对应：Deployment 还在就一直记着（Agent 只带最近 7 天的），快照写入之前补进去
	serviceWorkloads := servicememory.NewServiceWorkloadMemory(data.db.TracedServiceWorkloads)
	conformanceMemory := conformance.NewReportMemory().WithStore(data.db.ConformanceReport)
	if err := conformanceMemory.Restore(context.Background()); err != nil {
		log.Warn("接入体检的上一次结果没读回来，等 Station 下一次带", "err", err)
	}
	// 每个服务在页面上是第几种颜色：第一次见到时分好、记进库，要排在补上「见过的服务」之后
	serviceColors := servicenaming.NewColors(data.db.ServiceColors)
	if err := serviceColors.Load(context.Background()); err != nil {
		log.Warn("服务的颜色没读回来，收到快照时再读", "err", err)
	}
	logGaps := loggap.NewGapMemory() // 日志平时最长的空档（日志新鲜度判断流用），只在内存里

	// 代码来源：按镜像摘要读 OCI 标注（公开镜像匿名读，结果按摘要存库）、每个工作负载跑过哪些摘要；后台每分钟一轮，只读快照
	imageMeta := imagemeta.NewImageMetaCache(imagemeta.NewOCIReader(imageMetaRequestTimeout), data.db.CodeLocate, imagemeta.DefaultLimits)
	codeHistory := live.NewWorkloadHistory(data.db.CodeLocate)
	codeRefresher := codelocate.NewCodeSourceRefresher(data.store, data.store, imageMeta, codeHistory)

	// 初始化 Processor（写入路径）：收下快照就回 Agent，下面几步在后台按集群一份一份做
	proc := processor.NewProcessor(processor.Config{
		Store: data.store,
		// 链路服务名对应、接入体检的完整结果（只带摘要的那几份补成记下的）
		Enricher: processor.ChainEnrichers(serviceWorkloads, serviceColors, conformanceMemory, logGaps, detection.clocks, detection.nodeAgents, outside),
		OnSnapshotReceived: func(clusterID string) {
			// 同步事件到数据库
			if err := detection.eventPersist.Sync(clusterID); err != nil {
				log.Error("事件同步失败", "cluster", clusterID, "err", err)
			}
			// 更新 SLO 路由映射（时序数据已迁移，仅保留路由映射更新）
			if err := detection.sloRoutes.Sync(data.store, clusterID); err != nil {
				log.Error("SLO 路由映射更新失败", "cluster", clusterID, "err", err)
			}
			// AIOps 引擎处理
			detection.engine.OnSnapshot(clusterID)
			// 变更记录
			detection.changes.OnSnapshot(clusterID)
		},
		Meter: otel.Meter(processor.MeterName),
	})
	log.Info("数据处理器初始化完成")

	return intakeParts{
		serviceWorkloads: serviceWorkloads, conformance: conformanceMemory, serviceColors: serviceColors, logGaps: logGaps,
		imageMeta: imageMeta, codeRefresher: codeRefresher, processor: proc,
	}
}
