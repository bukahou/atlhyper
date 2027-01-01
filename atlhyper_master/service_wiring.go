// service_wiring.go 装配主控：查询与写入的服务。

package atlhyper_master

import (
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/query"
	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/services/runtimeview"
	"AtlHyper/atlhyper_master/wiring"
)

// serviceParts 页面、MCP 与 AI 工具读写数据的那一层
type serviceParts struct {
	query        *query.QueryService
	members      *operations.UserService
	facade       service.Service // 读与写合在一起的对外入口
	releaseWatch *releasecompare.Watcher
}

// newServices 读的先造（造好接回给错误合并与调查），再造各样写的，最后合成一个入口
func newServices(cfg *config.AppConfig, startup startupParts, modules moduleParts) serviceParts {
	// 初始化 Query（读取路径）— 全部依赖通过构造函数注入
	q := query.NewQueryService(query.QueryServiceDeps{
		Machines:   infraquery.MachineDeps{Registry: modules.machines, PublicURL: cfg.Server.PublicURL, Disks: modules.capacity, Health: modules.health},
		AIToolView: toolbase.ViewPolicy{ContentRetention: cfg.Database.AIToolResultRetention},
		About:      settingsquery.AboutDeps{SchemaVersion: modules.db.SchemaVersion, StartedAt: startup.startedAt},
		LogGaps:    modules.logGaps, Clocks: modules.Clocks, Telemetry: modules.TelemetryGaps, ChangeEventRepo: modules.db.ChangeEvents, WatchStart: modules.db.ClusterWatch,
		ActionPlanRepo: modules.db.ActionPlans, LongHistory: modules.hourStats,

		// 故障链证据在快照之外的几样数：探测、经 Agent 的接口与语句统计和日志、剖析、容量
		Evidence: incidentsquery.EvidenceSources{ProbeHosts: modules.probes, Agent: modules.evidence, Errors: modules.errorGroups,
			Profiles: modules.profiles, Rightsizing: modules.capacity, PlanProfiles: modules.profiles, Programs: modules.evidence},

		ServiceColors:      modules.serviceColors,
		IncidentOwnerRepo:  modules.db.IncidentOwners,
		AlertConditionRepo: modules.db.AlertConditions,
		ConditionTargets:   modules.conditions,
		PostmortemRepo:     modules.db.Postmortems,
		DeliveryRepo:       modules.db.NotifyDelivery,
		PodSeries:          modules.podMetrics,
		ProbeSeries:        modules.probes,
		EntryPaths:         modules.entryPaths,
		History:            modules.evidence,
		ProbeStatus:        modules.probes,
		ProbeList:          modules.probes,
		RuntimeSeries:      runtimeview.NewRuntimeReader(modules.queries),
		ErrorGroups:        modules.errorGroups,
		ErrorGroupNames:    modules.errorGroups,
		Store:              modules.store,
		Bus:                modules.bus,
		EventRepo:          modules.db.Event,
		SLORepo:            modules.db.SLO,
		AIOpsEngine:        modules.Engine,
		AIOpsAI:            modules.enricher,
		AdminRepos: query.AdminRepos{
			Audit:      modules.db.Audit,
			Command:    modules.db.Command,
			AIProvider: modules.db.AIProvider, AIKey: modules.db.AIKey,
			AIModel:  modules.db.AIModel,
			AIBudget: modules.db.AIRoleBudget,
			AIReport: modules.db.AIReport,
		},
		GitHubRepos: settingsquery.GitHubRepos{
			GitHubInstall: modules.db.GitHubInstall,
		},
		UserRepo:     modules.db.User,
		IdentityRepo: modules.db.UserIdentity, LocalAccounts: modules.localAccounts,

		ClusterRepo:       modules.db.Cluster,
		ClusterAuthStatus: startup.agentAuth,
		ClusterProtocol:   startup.agentProtocol,

		NotifyRepos: settingsquery.NotifyRepos{
			Policy: modules.db.NotifyPolicy, Deliveries: modules.db.NotifyDelivery,
			Receivers: modules.db.NotifyReceiver, Rules: modules.db.NotifyRule, Silences: modules.db.NotifySilence,
			SMTP: modules.db.NotifySMTP, AccountMails: modules.db.AccountMail, Windows: modules.db.MaintenanceWindows, Clusters: modules.db.Cluster,
		},

		ServiceAccountRepo: modules.db.ServiceAccount,
		APITokenRepo:       modules.db.APIToken,
	})
	modules.errorGroups.SetIncidentProgress(q) // 错误详情里挂着的那起事件查到哪一步
	modules.enricher.SetChanges(q)             // 上一份调查结论之后有没有新的变更：没有新证据时自动深度分析沿用它
	log.Info("查询层初始化完成")

	// SLO、GitHub 集成的写入服务
	sloOps, githubOps := operations.NewSLOService(modules.db.SLO), operations.NewGitHubService(modules.db.GitHubInstall)

	// 初始化成员管理的写入服务
	userOps := wiring.NewMemberService(cfg, modules.db, modules.sessions, modules.localAccounts, modules.programs, modules.accountMail)

	// 初始化集群注册表写入服务（登记、签发 Agent 令牌）
	clusterRegistryOps := operations.NewClusterRegistryService(modules.db.Cluster)

	// 初始化通知设置写入服务（策略、接收人、发件设置、路由规则、静默）
	notifyOps := operations.NewNotifyService(operations.NotifyRepos{
		Policy: modules.db.NotifyPolicy, Receivers: modules.db.NotifyReceiver, Rules: modules.db.NotifyRule, Silences: modules.db.NotifySilence,
		SMTP: modules.db.NotifySMTP, Windows: modules.db.MaintenanceWindows,
	}, wiring.RecentIdentity(cfg, modules.sessions))

	// 初始化服务账号写入服务（新建、修改、删除账号，签发与吊销访问令牌）
	serviceAccountOps := operations.NewServiceAccountService(modules.db.ServiceAccount, modules.db.APIToken, wiring.RecentIdentity(cfg, modules.sessions))

	// 组合统一 Service
	svc := service.NewService(q, modules.commands, modules.adminOps, sloOps, githubOps, userOps, clusterRegistryOps, notifyOps, serviceAccountOps)

	releaseWatch := wiring.WatchReleases(modules.Changes, svc, modules.db, modules.store, modules.queries, modules.hourStats)

	return serviceParts{query: q, members: userOps, facade: svc, releaseWatch: releaseWatch}
}
