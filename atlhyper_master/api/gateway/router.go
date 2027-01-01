// router.go 路由器：持有各处理函数要用的依赖，装配时逐个设置，最后交出一个 http.Handler。

package gateway

import (
	"context"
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
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Sessions 网页登录的会话（auth/session.Manager 满足）：每个请求核对访问令牌；登录建会话，刷新、退出
type Sessions interface {
	middleware.AccessVerifier
	accountHandler.SessionAPI
}

// Router 路由管理器
type Router struct {
	specs          []routeSpec
	agentLimit     func(http.Handler) http.Handler // 会向 Agent 现查的接口共用一个按调用者的额度（registerRoutes 里建）
	mux            *http.ServeMux
	service        service.Service
	sessions       Sessions
	database       *database.DB
	audits         *middleware.AuditRecorder
	aiService      ai.AIService
	analyzeTrigger aiopsHandler.AnalyzeTrigger
	ghClient       github.Client
	externalLogin  *externallogin.ExternalLogin // 可选，nil = 外部登录未启用
	localAccounts  accountHandler.LocalAccounts // 本地账号：登录、设密码、改密码
	programs       accountHandler.Programs      // 成员连着的外部程序
	// mcpVisibleTo 每一级经 MCP 看得到哪几样；nil = 没有打开 MCP 入口
	mcpVisibleTo func(level int) []model.MCPDataKind
	notifyTester adminHandler.NotifyTester // 可选，nil = 接收人测试发送不可用
	planner      actions.Planner
	autonomy     actions.AutonomySettings
	writing      settingsHandler.WritingLanguageSettings
	conditions   alertcond.Conditions
	detectors    detectorswitch.Switches
	profiles     profiles.Profiles
	capacity     capacity.Capacity
	errorGroups  errorgroups.ErrorGroups
	codeChanges  codechanges.CodeChanges
	codeSources  codeHandler.CodeSources
	codeLocate   codeHandler.CodeLocate
	probes       probes.Probes
	platform     infraHandler.PlatformHealth // 可选，nil = 集群底层接口 404
	environment  envcheck.Checker            // 可选，nil = 环境体检接口 404
	entryPaths   entrypath.EntryPaths        // 可选，nil = 入口路径接口 503
	machines     infraHandler.MachineOps     // 不在 K8s 里的机器：登记、改、吊销
	postmortems  postmortem.Postmortems
	incidentFlow incidentflow.Owners
	newUsuals    aiopsHandler.NewUsuals
	podMetrics   podmetrics.PodMetrics
	// conformanceRecheck 接入体检的立刻重查；nil = 接口 404
	conformanceRecheck servicesHandler.ConformanceRechecker
	agentQueries       *agentquery.Runner
	auditRetention     time.Duration
	// ownAITools AtlHyper 自己的 AI 工具清单与不在链路里的记录；零值 = 「AI 应用」页按工具那一栏只有链路里见过的
	ownAITools genai.OwnTools
	// conversationRetention AI 对话多久没再提问就删（提问页照着说）
	conversationRetention time.Duration
}

// SetExternalLogin 注入外部登录（可选）
func (r *Router) SetExternalLogin(m *externallogin.ExternalLogin) { r.externalLogin = m }

// SetLocalAccounts 注入本地账号（登录、设密码、改密码）
func (r *Router) SetLocalAccounts(a accountHandler.LocalAccounts) { r.localAccounts = a }

// SetNotifyTester 注入接收人测试发送（可选，由通知模块提供）
func (r *Router) SetNotifyTester(t adminHandler.NotifyTester) { r.notifyTester = t }

// SetAuditRetention 审计记录保留多久（审计页照着说）
func (r *Router) SetAuditRetention(d time.Duration) { r.auditRetention = d }

// SetOwnAITools 注入 AtlHyper 自己的 AI 工具清单与不在链路里的记录（「AI 应用」页按工具那一栏）
func (r *Router) SetOwnAITools(own genai.OwnTools) { r.ownAITools = own }

// SetConversationRetention AI 对话多久没再提问就删（提问页照着说）
func (r *Router) SetConversationRetention(d time.Duration) { r.conversationRetention = d }

// SetPlanner 注入方案服务（可选；没有时方案列表为空、写操作 404）
func (r *Router) SetPlanner(p actions.Planner) { r.planner = p }

// SetAutonomy 注入档位设置（A2）；nil = 档位接口返回 404
func (r *Router) SetAutonomy(a actions.AutonomySettings) { r.autonomy = a }

// SetWritingLanguage 注入后台调查与复盘的写作语言；nil = 接口返回 404
func (r *Router) SetWritingLanguage(w settingsHandler.WritingLanguageSettings) { r.writing = w }

// SetConditions 注入告警条件（A5）；nil = 列表为空、写操作 404
func (r *Router) SetConditions(c alertcond.Conditions) { r.conditions = c }

// SetDetectors 注入自带检测的开关；nil = 接口 404
func (r *Router) SetDetectors(d detectorswitch.Switches) { r.detectors = d }

// SetProfiles 注入按需剖析（S3）；nil = 接口 404
func (r *Router) SetProfiles(p profiles.Profiles) { r.profiles = p }

// SetCapacity 注入容量（S6）；nil = 接口 404
func (r *Router) SetCapacity(c capacity.Capacity) { r.capacity = c }

// SetCodeChanges 注入代码改动；nil = 接口 404
func (r *Router) SetCodeChanges(c codechanges.CodeChanges) { r.codeChanges = c }

// SetCodeSources 注入代码来源；nil = 接口 404
func (r *Router) SetCodeSources(c codeHandler.CodeSources) { r.codeSources = c }

// SetCodeLocate 出错的地方到代码、片段、提交、修改历史
func (r *Router) SetCodeLocate(c codeHandler.CodeLocate) { r.codeLocate = c }

// SetErrorGroups 注入错误合并（S4）；nil = 接口 404
func (r *Router) SetErrorGroups(e errorgroups.ErrorGroups) { r.errorGroups = e }

// SetPlatformHealth 注入集群底层的判断；nil = 接口 404
func (r *Router) SetPlatformHealth(p infraHandler.PlatformHealth) { r.platform = p }

// SetEnvironment 注入环境体检；nil = 接口 404
func (r *Router) SetEnvironment(c envcheck.Checker) { r.environment = c }

// SetProbes 注入外部探测（S1）；nil = 接口 404
func (r *Router) SetProbes(p probes.Probes) { r.probes = p }

// SetPrograms 注入成员连着的外部程序（允许页、已连接的程序）；visibleTo 每一级经 MCP 看得到哪几样，没打开 MCP 入口时为 nil
func (r *Router) SetPrograms(p accountHandler.Programs, visibleTo func(level int) []model.MCPDataKind) {
	r.programs, r.mcpVisibleTo = p, visibleTo
}

// SetEntryPaths 注入入口路径（设置 → 集群 → 入口路径）；nil = 接口 503
func (r *Router) SetEntryPaths(p entrypath.EntryPaths) { r.entryPaths = p }

// SetMachines 注入不在 K8s 里的机器的登记
func (r *Router) SetMachines(m infraHandler.MachineOps) { r.machines = m }

// SetPostmortems 注入复盘（A4）；nil = 复盘接口 404
func (r *Router) SetPostmortems(p postmortem.Postmortems) { r.postmortems = p }

// SetNewUsuals 注入「就当新的平时」（可选；没有时 404）
func (r *Router) SetNewUsuals(n aiopsHandler.NewUsuals) { r.newUsuals = n }

// SetIncidentFlow 注入事件处理流程（可选；没有时认领等写操作 404）
func (r *Router) SetIncidentFlow(f incidentflow.Owners) { r.incidentFlow = f }

// SetPodMetrics 注入 Pod 的资源曲线（C2）；nil = 接口 404
func (r *Router) SetPodMetrics(p podmetrics.PodMetrics) { r.podMetrics = p }

// SetAgentQueries 注入全 Master 共用的查询执行器；nil = 可观测各页自己用一个
func (r *Router) SetAgentQueries(q *agentquery.Runner) { r.agentQueries = q }

// SetConformanceRecheck 注入接入体检的立刻重查；nil = 接口 404
func (r *Router) SetConformanceRecheck(c servicesHandler.ConformanceRechecker) {
	r.conformanceRecheck = c
}

// NewRouter 创建路由管理器
func NewRouter(svc service.Service, db *database.DB, aiSvc ai.AIService, trigger aiopsHandler.AnalyzeTrigger, ghClient github.Client, sessions Sessions) *Router {
	return &Router{
		mux:            http.NewServeMux(),
		service:        svc,
		sessions:       sessions,
		database:       db,
		audits:         middleware.NewAuditRecorder(db.Audit, config.GlobalConfig.Server.ClientIPHeader),
		aiService:      aiSvc,
		analyzeTrigger: trigger,
		ghClient:       ghClient,
	}
}

// Handler 返回包装了中间件的 Handler
// 顺序: Logging -> LimitBody（请求体上限）-> RateLimitByClientIP（按地址限次）-> Authenticate（核对访问令牌、解析主体）-> mux（各路由自带权限检查）。
// 没有跨域放行：网页就在这个端口上、与接口同源，别的站的页面读不到这里的响应
func (r *Router) Handler() http.Handler {
	r.registerRoutes()
	limitBody := middleware.LimitBody(maxRequestBodyBytes())
	rateLimit := middleware.RateLimitByClientIP(positiveOr(config.GlobalConfig.Server.RateLimitPerMinute, 3000), config.GlobalConfig.Server.ClientIPHeader)
	return middleware.Logging(limitBody(rateLimit(middleware.Authenticate(r.sessions)(middleware.WithPeopleNames(r.service)(r.mux)))))
}

func positiveOr(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// loginLimited 登录类入口另按客户端地址限次（防止猜密码）
func loginLimited(h http.HandlerFunc) http.HandlerFunc {
	limit := middleware.RateLimitByClientIP(positiveOr(config.GlobalConfig.Server.LoginRateLimitPerMinute, 20), config.GlobalConfig.Server.ClientIPHeader)
	return limit(h).ServeHTTP
}

// defaultMaxRequestBodyBytes 配置缺省（如测试里未加载配置）时的请求体上限
const defaultMaxRequestBodyBytes = 1 << 20

func maxRequestBodyBytes() int64 {
	if n := config.GlobalConfig.Server.MaxRequestBodyBytes(); n > 0 {
		return n
	}
	return defaultMaxRequestBodyBytes
}

// healthCheck 健康检查（存活 / 就绪探针共用）：数据库 2 秒内 ping 不通就是 503
func (r *Router) healthCheck(w http.ResponseWriter, req *http.Request) {
	if r.database != nil && r.database.Conn != nil {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := r.database.Conn.PingContext(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("database unavailable"))
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}
