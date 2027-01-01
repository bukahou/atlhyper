// Package atlhyper_master 主控的核心包
//
// 本包提供 Master 的启动器，负责:
//   - 初始化所有依赖 (Store, CommandBus, Database, Processor, Query, CommandService, AgentSDK, Gateway)
//   - 依赖注入和组装
//   - 生命周期管理 (启动、运行、停止)
//
// 装配分段写，一段一个 *_wiring.go：入口下面的模块一段接一段在 newModules 里造（后一段要用的写在参数里），
// 入口（查询与写入、Station、通知、AI 工具、网关）在 NewMaster 里从造好的模块里取。
// 这个包只管先后；一样模块怎么造在子包 wiring 里，检测情形的测试（子包 scenarios）也从那里取
//
// 架构设计:
//   - 外部访问: Gateway → Query（读取）/ CommandService（写入）→ Store / CommandBus
//   - 内部处理: AgentSDK → Processor → Store; AgentSDK → CommandBus
//   - Gateway 禁止直接访问 Store
//
// 使用方式:
//
//	config.LoadConfig()
//	master, err := atlhyper_master.NewMaster()
//	master.Run(ctx)
package atlhyper_master

import (
	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/intake/hourstats"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/resolve/actions"
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/selfprofile"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
	"AtlHyper/common/logger"
)

var log = logger.Module("Master")

// Master 是主控的主结构体
type Master struct {
	store        datahub.Store
	bus          mq.CommandBus
	database     *database.DB
	recurJournal database.RecurrenceJournal // 复发日志（主库旁边另一个 SQLite 文件）；打不开时为 nil
	processor    processor.SnapshotProcessor
	service      service.Service
	agentSDK     *agentsdk.Server
	gateway      *gateway.Server
	// externalLogin 外部登录；没启用时为 nil
	externalLogin *externallogin.ExternalLogin
	localAccounts *localaccounts.LocalAccounts
	programs      *programaccess.ProgramAccess // 成员连着的外部程序（经 MCP）
	machines      *machines.Service            // 不在 K8s 里的机器
	selfProfile   *selfprofile.Server          // 自己的剖析端口；MASTER_PPROF_PORT 为 0 时不开
	eventPersist  *persist.EventPersistService
	alertManager  notify.AlertManager
	// AIOps 引擎与它的分析（事件变化触发的后台分析）
	aiopsEngine   aiops.Engine
	aiopsEnricher *investigation.Enricher
	// 只增不减的数据定期按保留期清理
	retentionJobs []retentionJob
	lostResults   *operations.CommandService // 把执行结果没记下来的指令在历史里记为结果未知（启动时与之后每分钟）
	planner       *actions.PlanService
	profileHints  *actions.ProfileSuggester // 服务慢而 CPU 不高时建议抓一次协程剖析
	conditions    *alertcond.Service
	postmortems   *postmortem.Service
	capacity      *capacity.Service
	health        *hosthealth.Book
	errorGroups   *errorgroups.Service
	hourStats     *hourstats.Service
	releaseWatch  *releasecompare.Watcher
	telemetry     *telemetry.Provider

	// 链路服务名与 Deployment 的对应（Master 记下并存库），快照进 DataHub 之前补进去
	serviceWorkloads servicememory.Memory

	// 代码来源：镜像标注的缓存（启动时读回）与后台任务（版本历史、读镜像标注）
	imageMeta     *imagemeta.Cache
	codeRefresher *codelocate.Refresher
}

// startupParts 打开任何资源之前就定下来的
type startupParts struct {
	startedAt     time.Time
	agentEntry    agentEntrySettings
	location      *time.Location // 运维时区
	telemetry     *telemetry.Provider
	agentAuth     *agentsdk.AuthStatusTracker
	agentProtocol *agentsdk.ProtocolStatusTracker
}

// readStartup 配置写错的在这里就启动失败
func readStartup(cfg *config.AppConfig) (startupParts, error) {
	startedAt := time.Now()

	// 校验 Agent 入口配置：认证模式写错时在打开任何资源之前就失败
	agentEntry, err := resolveAgentEntrySettings(cfg.AgentSDK)
	if err != nil {
		return startupParts{}, fmt.Errorf("Station 入口配置无效: %w", err)
	}
	// 运维时区写错同样启动即失败（不静默退回 UTC）
	opsLocation, err := cfg.Server.Location()
	if err != nil {
		return startupParts{}, err
	}
	if err := wiring.CheckAISeed(cfg.AI.Seed); err != nil {
		return startupParts{}, err
	}
	// AtlHyper 自己的链路（OTLP，经采集器进 ClickHouse）；没配导出地址时不导出
	tel, err := telemetry.Setup(context.Background(), cfg.Telemetry)
	if err != nil {
		return startupParts{}, fmt.Errorf("初始化 OpenTelemetry: %w", err)
	}

	// 各集群最近一次上报是否带了有效令牌：Agent 入口写，集群管理页读
	agentAuthStatus := agentsdk.NewAuthStatusTracker()
	// 各集群代理的协议版本与因版本被拒的情况：Agent 入口写，集群管理页读
	agentProtocolStatus := agentsdk.NewProtocolStatusTracker(time.Now)

	return startupParts{startedAt: startedAt, agentEntry: agentEntry, location: opsLocation, telemetry: tel, agentAuth: agentAuthStatus, agentProtocol: agentProtocolStatus}, nil
}

// moduleParts 各个入口（页面与接口、Station、通知、AI 工具）下面的全部模块，入口要什么从这里取
type moduleParts struct {
	storageParts
	accessParts
	*wiring.Detection
	intakeParts
	stationReadParts
	investigatingParts
	watchingParts
}

// newModules 一段造好了才轮到下一段：后一段要用的，写在它的参数里。库打开之后哪一段失败，都先关库再返回
func newModules(cfg *config.AppConfig, opsLocation *time.Location) (_ moduleParts, err error) {
	data, err := openStorage(cfg)
	if err != nil {
		return moduleParts{}, err
	}
	defer func() {
		if err != nil {
			closeStores(data.db, nil)
		}
	}()
	access, err := newAccess(cfg, data)
	if err != nil {
		return moduleParts{}, err
	}

	// 种子 AI Provider（从环境变量自动创建，仅首次无数据时生效）
	if err := database.SeedAIProvider(context.Background(), data.db, database.AIProviderSeed(cfg.AI.Seed)); err != nil {
		log.Warn("AI Provider 种子初始化失败", "err", err)
	}

	detection, err := newDetection(cfg, data)
	if err != nil {
		return moduleParts{}, err
	}
	intake := newIntake(data, access.machines, detection)
	reads := newStationReads(data, detection.Engine)
	investigating := newInvestigating(cfg, opsLocation, data, detection.Engine, reads)
	watching := newWatching(cfg, data, access.machines, detection, reads, investigating)

	return moduleParts{data, access, detection, intake, reads, investigating, watching}, nil
}

// closeStores 关掉主库与复发日志（没打开的为 nil）：停机的最后一步，与启动到一半失败时
func closeStores(db *database.DB, journal database.RecurrenceJournal) {
	if journal != nil {
		if err := journal.Close(); err != nil {
			log.Error("关闭复发日志库失败", "err", err)
		}
	}
	if err := db.Close(); err != nil {
		log.Error("关闭数据库失败", "err", err)
	}
}

// NewMaster 创建并初始化 Master 实例
func NewMaster() (_ *Master, err error) {
	cfg := &config.GlobalConfig
	startup, err := readStartup(cfg)
	if err != nil {
		return nil, err
	}
	modules, err := newModules(cfg, startup.location)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			closeStores(modules.db, modules.RecurJournal)
		}
	}()

	services := newServices(cfg, startup, modules)

	agentServer := newAgentServer(cfg, startup, modules)
	alertMgr, err := newNotifier(cfg, startup.location, modules)
	if err != nil {
		return nil, err
	}

	ghClient, codeHost := newGitHubReads(cfg, modules.db)
	tools, err := newAITools(cfg, modules, services, codeHost)
	if err != nil {
		return nil, err
	}

	gw, externalLogin, err := newGateway(cfg, modules, services, tools, ghClient, alertMgr)
	if err != nil {
		return nil, err
	}

	return &Master{
		store:         modules.store,
		bus:           modules.bus,
		database:      modules.db,
		recurJournal:  modules.RecurJournal,
		processor:     modules.processor,
		service:       services.facade,
		agentSDK:      agentServer,
		gateway:       gw,
		externalLogin: externalLogin,
		localAccounts: modules.localAccounts,
		programs:      modules.programs,
		machines:      modules.machines,
		selfProfile:   selfprofile.NewSelfProfileServer(cfg.Server.PprofPort),
		eventPersist:  modules.EventPersist,
		alertManager:  alertMgr,
		aiopsEngine:   modules.Engine,
		aiopsEnricher: modules.enricher,
		planner:       modules.planner,
		profileHints:  modules.profileHints,
		conditions:    modules.conditions,
		postmortems:   modules.postmortems,
		capacity:      modules.capacity,
		health:        modules.health,
		errorGroups:   modules.errorGroups,
		hourStats:     modules.hourStats,
		releaseWatch:  services.releaseWatch,
		telemetry:     startup.telemetry,

		serviceWorkloads: modules.serviceWorkloads,
		imageMeta:        modules.imageMeta,
		codeRefresher:    modules.codeRefresher,

		lostResults: modules.commands,

		retentionJobs: retentionJobs(cfg, modules),
	}, nil
}
