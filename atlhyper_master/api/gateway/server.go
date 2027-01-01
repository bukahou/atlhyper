// Gateway HTTP Server（Web API、网页与外部程序的几处，分工见 front_door.go）
// Gateway 是外部访问层，禁止直接访问 DataHub
// 读取通过 Service 统一接口
//
// 路由注册见 routes.go
package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/code/codechanges"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/services/genai"
	"AtlHyper/atlhyper_master/services/profiles"

	accountHandler "AtlHyper/atlhyper_master/api/gateway/handler/account"
	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	aiopsHandler "AtlHyper/atlhyper_master/api/gateway/handler/aiops"
	codeHandler "AtlHyper/atlhyper_master/api/gateway/handler/code"
	infraHandler "AtlHyper/atlhyper_master/api/gateway/handler/infra"
	servicesHandler "AtlHyper/atlhyper_master/api/gateway/handler/services"
	settingsHandler "AtlHyper/atlhyper_master/api/gateway/handler/settings"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/api/webui"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/httpserve"
	"AtlHyper/common/logger"
)

var serverLog = logger.Module("Gateway")

// Server Gateway HTTP Server
type Server struct {
	port               int
	service            service.Service
	sessions           Sessions
	database           *database.DB
	aiService          ai.AIService
	analyzeTrigger     aiopsHandler.AnalyzeTrigger
	ghClient           github.Client
	externalLogin      *externallogin.ExternalLogin
	localAccounts      accountHandler.LocalAccounts
	notifyTester       adminHandler.NotifyTester
	planner            actions.Planner
	autonomy           actions.AutonomySettings
	writing            settingsHandler.WritingLanguageSettings
	conditions         alertcond.Conditions
	detectors          detectorswitch.Switches
	profiles           profiles.Profiles
	capacity           capacity.Capacity
	errorGroups        errorgroups.ErrorGroups
	codeChanges        codechanges.CodeChanges
	codeSources        codeHandler.CodeSources
	codeLocate         codeHandler.CodeLocate
	probes             probes.Probes
	platform           infraHandler.PlatformHealth
	environment        envcheck.Checker
	mcp                MCPEntry
	machines           Machines
	programs           accountHandler.Programs
	entryPaths         entrypath.EntryPaths
	postmortems        postmortem.Postmortems
	incidentFlow       incidentflow.Owners
	newUsuals          aiopsHandler.NewUsuals
	podMetrics         podmetrics.PodMetrics
	conformanceRecheck servicesHandler.ConformanceRechecker
	agentQueries       *agentquery.Runner
	auditRetention     time.Duration
	// conversationRetention AI 对话多久没再提问就删
	conversationRetention time.Duration
	ownAITools            genai.OwnTools
	httpServer            *http.Server
	router                *Router
}

// MCPEntry MCP 入口（mcpserver.Server 满足）
type MCPEntry interface {
	Handler() http.Handler
	// VisibleTo 这一级经它看得到哪几样
	VisibleTo(level int) []model.MCPDataKind
}

// Machines 不在 K8s 里的机器（machines.Service 满足）：设置页的登记，与机器自己来的那一侧
type Machines interface {
	infraHandler.MachineOps
	machines.Intake
}

// Config Server 配置
type Config struct {
	Port           int
	Service        service.Service
	Sessions       Sessions // 网页登录的会话（必填）
	Database       *database.DB
	AIService      ai.AIService                 // 可选，nil 表示 AI 功能未启用
	AnalyzeTrigger aiopsHandler.AnalyzeTrigger  // 可选，nil 表示深度分析未启用
	GitHubClient   github.Client                // 可选，nil 表示 GitHub 集成未配置
	ExternalLogin  *externallogin.ExternalLogin // 可选，nil 表示外部登录未启用
	LocalAccounts  accountHandler.LocalAccounts // 本地账号：登录、设密码、改密码（必填）
	NotifyTester   adminHandler.NotifyTester    // 可选，nil 表示接收人测试发送不可用
	Planner        actions.Planner              // 可选，nil 表示方案功能没有接上
	Autonomy       actions.AutonomySettings     // 可选，nil 表示档位设置没有接上
	// WritingLanguage 后台调查与复盘的写作语言；nil 表示没有接上
	WritingLanguage settingsHandler.WritingLanguageSettings
	Conditions      alertcond.Conditions        // 可选，nil 表示告警条件没有接上
	Detectors       detectorswitch.Switches     // 可选，nil 表示自带检测的开关没有接上
	Profiles        profiles.Profiles           // 可选，nil 表示按需剖析没有接上
	Capacity        capacity.Capacity           // 可选，nil 表示容量没有接上
	ErrorGroups     errorgroups.ErrorGroups     // 可选，nil 表示错误合并没有接上
	CodeChanges     codechanges.CodeChanges     // 可选，nil 表示代码改动没有接上
	CodeSources     codeHandler.CodeSources     // 可选，nil 表示代码来源没有接上
	CodeLocate      codeHandler.CodeLocate      // 可选，nil 表示定位到代码没有接上
	Probes          probes.Probes               // 可选，nil 表示外部探测没有接上
	PlatformHealth  infraHandler.PlatformHealth // 可选，nil 表示集群底层的检查没有接上
	Environment     envcheck.Checker            // 可选，nil 表示环境体检没有接上
	// MCP MCP 入口，与网页同一个端口；nil 表示没有打开
	MCP MCPEntry
	// Machines 不在 K8s 里的机器：安装脚本与收它们送来的，与网页同一个端口（必填）
	Machines Machines
	// Programs 成员连着的外部程序：授权的几个端点、允许页与「已连接的程序」（必填，没打开 MCP 入口时也要）
	Programs     accountHandler.Programs
	EntryPaths   entrypath.EntryPaths   // 可选，nil 表示入口路径没有接上
	Postmortems  postmortem.Postmortems // 可选，nil 表示复盘没有接上
	NewUsuals    aiopsHandler.NewUsuals // 可选，nil 表示「就当新的平时」没有接上
	IncidentFlow incidentflow.Owners    // 可选，nil 表示事件处理流程没有接上
	PodMetrics   podmetrics.PodMetrics  // 可选，nil 表示 Pod 的资源曲线没有接上
	// AgentQueries 全 Master 共用的查询执行器（相同的查询只查一次）；nil = 可观测各页自己用一个
	AgentQueries *agentquery.Runner
	// ConformanceRecheck 可选，nil 表示接入体检的立刻重查没有接上
	ConformanceRecheck servicesHandler.ConformanceRechecker
	AuditRetention     time.Duration // 审计记录保留多久（审计页照着说；<= 0 表示不清理）
	// ConversationRetention AI 对话多久没再提问就删（提问页照着说；<= 0 表示不清理）
	ConversationRetention time.Duration
	// OwnAITools AtlHyper 自己的 AI 工具清单与不在链路里的记录（「AI 应用」页按工具那一栏；零值 = 只有链路里见过的）
	OwnAITools genai.OwnTools
}

const healthPath = "/health"

// untracedPaths 网关不记段的路径：存活 / 就绪探针（每几秒一次、没有信息量）；AI 对话（流式响应，一次几十秒到几分钟，
// 记成段会让延迟统计只剩它）
var untracedPaths = []string{healthPath, "/api/v2/ai/chat"}

// NewServer 创建 Server
func NewServer(cfg Config) *Server {
	return &Server{
		port:               cfg.Port,
		service:            cfg.Service,
		sessions:           cfg.Sessions,
		database:           cfg.Database,
		aiService:          cfg.AIService,
		analyzeTrigger:     cfg.AnalyzeTrigger,
		ghClient:           cfg.GitHubClient,
		externalLogin:      cfg.ExternalLogin,
		localAccounts:      cfg.LocalAccounts,
		notifyTester:       cfg.NotifyTester,
		planner:            cfg.Planner,
		autonomy:           cfg.Autonomy,
		writing:            cfg.WritingLanguage,
		conditions:         cfg.Conditions,
		detectors:          cfg.Detectors,
		profiles:           cfg.Profiles,
		capacity:           cfg.Capacity,
		errorGroups:        cfg.ErrorGroups,
		codeChanges:        cfg.CodeChanges,
		codeSources:        cfg.CodeSources,
		codeLocate:         cfg.CodeLocate,
		probes:             cfg.Probes,
		platform:           cfg.PlatformHealth,
		environment:        cfg.Environment,
		mcp:                cfg.MCP,
		machines:           cfg.Machines,
		programs:           cfg.Programs,
		entryPaths:         cfg.EntryPaths,
		postmortems:        cfg.Postmortems,
		incidentFlow:       cfg.IncidentFlow,
		newUsuals:          cfg.NewUsuals,
		podMetrics:         cfg.PodMetrics,
		conformanceRecheck: cfg.ConformanceRecheck,
		agentQueries:       cfg.AgentQueries,
		auditRetention:     cfg.AuditRetention,

		conversationRetention: cfg.ConversationRetention,
		ownAITools:            cfg.OwnAITools,
	}
}

// Start 启动 Server
func (s *Server) Start() error {
	pages, err := webui.NewPageHandler(webui.Embedded(), buildinfo.Version())
	if err != nil {
		return err
	}
	// 使用 Router 统一管理路由（见 routes.go）
	router := NewRouter(s.service, s.database, s.aiService, s.analyzeTrigger, s.ghClient, s.sessions)
	s.router = router
	router.SetExternalLogin(s.externalLogin)
	router.SetLocalAccounts(s.localAccounts)
	router.SetNotifyTester(s.notifyTester)
	router.SetPlanner(s.planner)
	router.SetAutonomy(s.autonomy)
	router.SetWritingLanguage(s.writing)
	router.SetConditions(s.conditions)
	router.SetDetectors(s.detectors)
	router.SetProfiles(s.profiles)
	router.SetCapacity(s.capacity)
	router.SetErrorGroups(s.errorGroups)
	router.SetCodeChanges(s.codeChanges)
	router.SetCodeSources(s.codeSources)
	router.SetCodeLocate(s.codeLocate)
	router.SetProbes(s.probes)
	router.SetPlatformHealth(s.platform)
	router.SetEnvironment(s.environment)
	door := ProgramDoorConfig{Issuer: s.programs, ClientIPHeader: config.GlobalConfig.Server.ClientIPHeader}
	if s.mcp != nil {
		door.MCP = s.mcp.Handler()
		router.SetPrograms(s.programs, s.mcp.VisibleTo)
	} else {
		router.SetPrograms(s.programs, nil)
	}
	router.SetEntryPaths(s.entryPaths)
	router.SetMachines(s.machines)
	router.SetPostmortems(s.postmortems)
	router.SetIncidentFlow(s.incidentFlow)
	router.SetNewUsuals(s.newUsuals)
	router.SetPodMetrics(s.podMetrics)
	router.SetConformanceRecheck(s.conformanceRecheck)
	router.SetAgentQueries(s.agentQueries)
	router.SetAuditRetention(s.auditRetention)
	router.SetConversationRetention(s.conversationRetention)
	router.SetOwnAITools(s.ownAITools)

	s.httpServer = &http.Server{
		Addr:              fmt.Sprintf(":%d", s.port),
		Handler:           frontDoor(router.Handler(), newProgramDoor(door), newMachineDoor(MachineDoorConfig{Machines: s.machines, ClientIPHeader: door.ClientIPHeader}), pages),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// 普通接口的写超时；AI 对话的流式响应在处理器里逐块续期、MCP 入口按工具的时限放宽，不受它截断
		WriteTimeout: 60 * time.Second,
		// 留着不用的连接比入口的代理留得久（常见的是 60 秒）：由代理先关。这边先关的话，代理正好拿它发来请求就会失败
		IdleTimeout: 2 * time.Minute,
	}

	if err := httpserve.Start(s.httpServer, func(err error) { serverLog.Error("服务器错误", "err", err) }); err != nil {
		return fmt.Errorf("启动 Web API: %w", err)
	}
	serverLog.Info("启动服务器", "port", s.port)
	return nil
}

// 停止时的上限：等进行中的请求、再等它们的审计写完（关库在这之后）
const (
	shutdownTimeout   = 5 * time.Second
	auditDrainTimeout = 5 * time.Second
)

// Stop 停止 Server：先不再收请求、等进行中的收尾，再等审计写完；都有上限
func (s *Server) Stop() error {
	if s.httpServer == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	shutdownErr := s.httpServer.Shutdown(ctx)
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), auditDrainTimeout)
	defer cancelDrain()
	if err := s.router.audits.Drain(drainCtx); err != nil {
		return errors.Join(shutdownErr, fmt.Errorf("还有审计没写完，不再等: %w", err))
	}
	return shutdownErr
}
