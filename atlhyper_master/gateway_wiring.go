// gateway_wiring.go 装配主控：页面与接口的入口。

package atlhyper_master

import (
	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/wiring"
)

// newGateway 页面与接口的入口，连同接在同一个端口上的 MCP 与外部登录（后两样没启用时为 nil）
func newGateway(cfg *config.AppConfig, modules moduleParts, services serviceParts, tools aiToolParts, ghClient github.Client, alertMgr *notify.Manager) (*gateway.Server, *externallogin.ExternalLogin, error) {
	// MCP 入口（可选），与网页同一个端口
	var mcpEntry gateway.MCPEntry
	var err error
	if modules.programs.Enabled() {
		if mcpEntry, err = wiring.NewMCPServer(cfg, services.facade, modules.db, modules.programs, modules.aiService.Tools(), tools.base); err != nil {
			return nil, nil, err
		}
	}

	// 初始化 Gateway
	// 外部登录（可选）
	externalLogin, err := wiring.NewExternalLogin(cfg, modules.db, services.facade, services.members.SignOutEverywhere, modules.sessions)
	if err != nil {
		return nil, nil, err
	}

	// 事件处理流程（A3）：转交对象要有处理事件的权限（取自网关的权限表）；认领、转交、放手各发一条说明
	incidentFlow := incidentflow.NewIncidentFlow(modules.db.IncidentOwners, modules.db.AIOpsIncident, modules.db.User, func(role int) bool {
		return middleware.Allowed(role, middleware.PermIncidentManage)
	})
	incidentFlow.SubscribeActivity(alertMgr.OnIncidentActivity)

	if cfg.Server.ClientIPHeader == "" {
		log.Warn("未配置 MASTER_GATEWAY_CLIENT_IP_HEADER：审计记录的地址与按地址限流只能看到入口代理，所有客户端共用一个限流额度")
	}
	gw := gateway.NewServer(gateway.Config{
		MCP:                mcpEntry,
		Programs:           modules.programs,
		Machines:           modules.machines,
		Port:               cfg.Server.GatewayPort,
		Service:            services.facade,
		Sessions:           modules.sessions,
		Database:           modules.db,
		AIService:          modules.aiService,
		AnalyzeTrigger:     modules.enricher,
		GitHubClient:       ghClient,
		ExternalLogin:      externalLogin,
		LocalAccounts:      modules.localAccounts,
		NotifyTester:       alertMgr, // 接收人测试发送走网关（同一套权限与审计）
		Planner:            modules.planner,
		Autonomy:           modules.autonomy,
		WritingLanguage:    modules.writingLanguage,
		Conditions:         modules.conditions,
		Capacity:           modules.capacity,
		ErrorGroups:        modules.errorGroups,
		CodeChanges:        tools.codeChanges,
		CodeSources:        tools.codeSources,
		CodeLocate:         tools.codeSources,
		Profiles:           modules.profiles,
		Detectors:          modules.detectors,
		Probes:             modules.probes,
		PlatformHealth:     modules.platformHealth,
		Environment:        tools.environment,
		EntryPaths:         modules.entryPaths,
		Postmortems:        modules.postmortems,
		IncidentFlow:       incidentFlow,
		NewUsuals:          modules.engine,
		PodMetrics:         modules.podMetrics,
		AgentQueries:       modules.queries,
		ConformanceRecheck: conformance.NewRechecker(modules.commands, nil).WithMemory(modules.conformance).WithCodeSources(tools.codeSources),
		AuditRetention:     cfg.Database.AuditRetention,

		ConversationRetention: cfg.Database.AIConversationRetention,
		OwnAITools:            wiring.OwnAITools(cfg, modules.aiService.Tools().Names(), modules.programs.Enabled(), modules.db.AIToolStats),
	})
	log.Info("Gateway 初始化完成", "port", cfg.Server.GatewayPort)

	return gw, externalLogin, nil
}
