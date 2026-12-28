// atlhyper_master_v2/config/types.go
// 配置结构体定义：环境变量名、默认值、必填都写在字段标签上（caarlos0/env），这里是唯一出处。
package config

import (
	"cmp"
	"time"

	"AtlHyper/model_v3/testtools"
)

// ServerConfig 服务器配置
type ServerConfig struct {
	GatewayPort  int `env:"MASTER_GATEWAY_PORT" envDefault:"8080"`  // Gateway 端口（Web/API）
	AgentSDKPort int `env:"MASTER_AGENTSDK_PORT" envDefault:"8081"` // AgentSDK 端口（Agent 数据上报）
	// PprofPort 只开 /debug/pprof/ 的剖析端口（给 Agent 按需抓 Master 自己的剖析）；0 = 不开
	PprofPort int `env:"MASTER_PPROF_PORT" envDefault:"0"`
	// PublicURL 用户从浏览器访问本系统的地址（如 https://atlhyper.example.com），用来在通知里生成页面链接、算出外部登录的回调地址。
	// 可空：不配时通知里不带链接，也不能开外部登录
	PublicURL string `env:"MASTER_PUBLIC_URL"`
	// Timezone 通知消息里时间的显示时区（IANA 名，如 Asia/Tokyo）。只影响显示，存储与接口一律 UTC
	Timezone string `env:"MASTER_TIMEZONE" envDefault:"UTC"`
	// ClientIPHeader 最外层入口（如 CDN）覆盖写入真实客户端地址的头名（如 CF-Connecting-IP）。
	// 空 = 不信任任何头，取 TCP 对端地址；⛔ 不要配成 X-Forwarded-For（客户端可以伪造）
	ClientIPHeader string `env:"MASTER_GATEWAY_CLIENT_IP_HEADER"`
	// MaxBodyKB Web API 单个请求体的上限（KB）
	MaxBodyKB int `env:"MASTER_GATEWAY_MAX_BODY_KB" envDefault:"1024"`
	// RateLimitPerMinute 每个客户端地址每分钟的 Web API 请求上限（兜底）
	RateLimitPerMinute int `env:"MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE" envDefault:"3000"`
	// LoginRateLimitPerMinute 每个客户端地址每分钟的登录尝试上限（密码登录与外部登录）
	LoginRateLimitPerMinute int `env:"MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE" envDefault:"20"`
}

// MaxRequestBodyBytes Web API 单个请求体的上限（字节）
func (s ServerConfig) MaxRequestBodyBytes() int64 { return int64(s.MaxBodyKB) << 10 }

// AgentSDKConfig Agent 入口（AgentSDK）的认证与限额配置
type AgentSDKConfig struct {
	AuthMode      string `env:"MASTER_AGENT_AUTH_MODE" envDefault:"enforce"`      // Agent 令牌认证模式: off / warn / enforce（启动时校验，未知值启动失败；默认取最严的，放宽要显式写）
	MaxSnapshotMB int    `env:"MASTER_AGENTSDK_MAX_SNAPSHOT_MB" envDefault:"256"` // 单份快照的大小上限（MB，压缩前后都适用）
}

// DataHubConfig DataHub 配置
type DataHubConfig struct {
	EventRetention    time.Duration `env:"MASTER_DATAHUB_EVENT_RETENTION" envDefault:"30m"`    // Event 保留时间
	HeartbeatExpire   time.Duration `env:"MASTER_DATAHUB_HEARTBEAT_EXPIRE" envDefault:"45s"`   // 心跳过期时间
	SnapshotRetention time.Duration `env:"MASTER_DATAHUB_SNAPSHOT_RETENTION" envDefault:"15m"` // OTel 快照时间线保留时间
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Type string `env:"MASTER_DB_TYPE" envDefault:"sqlite"`         // 类型：目前只实现了 sqlite
	Path string `env:"MASTER_DB_PATH" envDefault:"data/master.db"` // SQLite 路径（默认值即 DefaultDBPath；同目录还有复发日志库）

	CommandHistoryRetention time.Duration `env:"MASTER_COMMAND_HISTORY_RETENTION" envDefault:"2160h"` // 90 天
	AuditRetention          time.Duration `env:"MASTER_AUDIT_RETENTION" envDefault:"4320h"`           // 180 天
	AIOpsIncidentRetention  time.Duration `env:"MASTER_AIOPS_INCIDENT_RETENTION" envDefault:"4320h"`  // 180 天；只删已恢复的事件，连同它的成员、时间线、处理人、复盘、方案；不挂在事件上的方案按同一个时长、从方案结束时算
	AIReportRetention       time.Duration `env:"MASTER_AI_REPORT_RETENTION" envDefault:"4320h"`       // 180 天
	// AIToolResultRetention AI 读到的内容档原文（对话里的工具结果、调查步骤的结果摘要）留多久：到期只清内容、行保留
	AIToolResultRetention time.Duration `env:"MASTER_AI_TOOL_RESULT_RETENTION" envDefault:"720h"` // 30 天
	// AIConversationRetention AI 对话留多久：从最后一次提问算（还在用的不删），到期连同消息一起删
	AIConversationRetention time.Duration `env:"MASTER_AI_CONVERSATION_RETENTION" envDefault:"4320h"` // 180 天
}

// EventConfig Event 持久化配置
type EventConfig struct {
	RetentionDays   int           `env:"MASTER_EVENT_RETENTION_DAYS" envDefault:"30"`   // 保留天数
	MaxCount        int           `env:"MASTER_EVENT_MAX_COUNT" envDefault:"100000"`    // 单集群最大事件数
	CleanupInterval time.Duration `env:"MASTER_EVENT_CLEANUP_INTERVAL" envDefault:"1h"` // 清理检查间隔
}

// TimeoutConfig 超时配置
type TimeoutConfig struct {
	CommandPoll time.Duration `env:"MASTER_TIMEOUT_COMMAND_POLL" envDefault:"60s"` // 长轮询超时
}

// AgentReadsConfig 只读的指令（页面与 AI 工具经 Agent 的查询）最多同时在一个集群的 Agent 上跑几条，随取指令的响应给 Agent。
// 会改集群的指令不受它影响，始终一条一条做。ClickHouse 上同时跑几条另由 Agent 的连接数封顶，调大这里不会让它多跑
type AgentReadsConfig struct {
	PageQueries int `env:"MASTER_AGENT_PARALLEL_PAGE_QUERIES" envDefault:"4"`
	AIQueries   int `env:"MASTER_AGENT_PARALLEL_AI_QUERIES" envDefault:"2"`
}

// maxAgentReads 上面两个数各自的上限
const maxAgentReads = 8

// JWTConfig 访问令牌（JWT）的签名密钥。凭据加密另用 EncryptionConfig；
// 此前的加密密钥由它派生，所以启动时它排在最后一把只用于解密的旧密钥（见 master.go）
type JWTConfig struct {
	SecretKey string `env:"MASTER_JWT_SECRET,required,notEmpty"` // JWT 密钥（凭证：无默认值，≥ 32 字节）
}

// SessionConfig 网页登录的会话：短期的访问令牌 + 可轮换的刷新令牌（会话记在库里，见 auth/session）。
// 一直在用就一直续；闲置满 IdleTimeout 过期；满 MaxLifetime 必须重新登录。取值范围见 loader.go 的 validate
type SessionConfig struct {
	AccessTTL   time.Duration `env:"MASTER_SESSION_ACCESS_TTL" envDefault:"15m"`    // 访问令牌有效期
	IdleTimeout time.Duration `env:"MASTER_SESSION_IDLE_TIMEOUT" envDefault:"168h"` // 闲置多久过期（7 天）
	MaxLifetime time.Duration `env:"MASTER_SESSION_MAX_LIFETIME" envDefault:"720h"` // 最长多久必须重新登录（30 天）
}

// MCPConfig MCP 入口（给外部 AI 客户端调用只读工具；每个请求都要带访问令牌）
type MCPConfig struct {
	Port               int `env:"MASTER_MCP_PORT" envDefault:"0"`                    // 监听端口；0 = 不启用
	RateLimitPerMinute int `env:"MASTER_MCP_RATE_LIMIT_PER_MINUTE" envDefault:"120"` // 每枚令牌每分钟的请求数
	MaxResultChars     int `env:"MASTER_MCP_MAX_RESULT_CHARS" envDefault:"20000"`    // 单次工具结果的字符上限（超出截断并标记）

	OAuth MCPOAuthConfig
}

// MCPOAuthConfig MCP 入口当 OAuth 资源服务器：认外部授权服务器签给本入口的访问令牌（RFC 9068 JWT），按令牌里的人认出成员。
// 三项都不配 = 关闭（只认服务账号令牌、不提供资源元数据）；配了就三项都要配，且都是 https 地址。⛔ 无默认值
type MCPOAuthConfig struct {
	Issuer   string `env:"MASTER_MCP_OAUTH_ISSUER"`   // 授权服务器的签发方：令牌的 iss 逐字等于它，也按它查外部身份
	JWKSURL  string `env:"MASTER_MCP_OAUTH_JWKS_URL"` // 签发方的公钥集（JWKS）地址
	Resource string `env:"MASTER_MCP_OAUTH_RESOURCE"` // 本入口的资源地址（客户端连的 MCP 地址，逐字）：令牌的 aud 与资源元数据的 resource
}

// Enabled 三项里配了任何一项即视为开启（缺的由校验报出）
func (c MCPOAuthConfig) Enabled() bool {
	return c.Issuer != "" || c.JWKSURL != "" || c.Resource != ""
}

// TelemetryConfig AtlHyper 自己的链路与运行时指标（OpenTelemetry 的标准变量；导出地址没配时不导出）
type TelemetryConfig struct {
	// OTLPEndpoint OTLP gRPC 导出地址（如 http://otel-collector:4317）；空 = 不导出
	OTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	// ServiceName 链路与指标里的 service.name：与集群里 Master 的 K8s Service 同名，服务页才能对上
	ServiceName string `env:"OTEL_SERVICE_NAME" envDefault:"atlhyper-controller"`
	// PodNamespace / PodName 所在的命名空间与 Pod（Downward API 注入；没有时留空）
	PodNamespace string `env:"POD_NAMESPACE"`
	PodName      string `env:"POD_NAME"`
}

// EncryptionConfig 凭据加密（模型服务 API Key、通知发件与接收人配置落库前加密）。
// 另从它派生设定码与「登录过的设备」凭据的密钥（auth/localaccounts）：轮换时旧的还在 PreviousKeys 里就照旧认；
// 旧的拿掉（或丢了）之后，没用掉的设定码作废、每台设备要重新登录一次才又算登录过的。密码不受影响
type EncryptionConfig struct {
	Key          string  `env:"MASTER_ENCRYPTION_KEY,required,notEmpty"` // 当前加密密钥（凭证：无默认值，≥ 32 字节）
	PreviousKeys CSVList `env:"MASTER_ENCRYPTION_PREVIOUS_KEYS"`         // 只用于解密的旧密钥（轮换加密密钥时用，逗号分隔）
	// DiscardUndecryptable 密钥丢了时的显式放宽，平时不设：值是密钥与库不匹配时启动报错里给出的指纹，对上时清掉解不开的凭据
	// （模型 API Key、发件设置、接收人配置）并用当前密钥重写校验值；对不上照旧启动失败。指纹只对那一次有效，留着也不会再清
	DiscardUndecryptable string `env:"MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE"`
}

// AdminConfig 第一个管理员：库里还没有这个账号时建出来，已经有的不动（之后改这里的密码不起作用）
type AdminConfig struct {
	Username    string `env:"MASTER_ADMIN_USERNAME,required,notEmpty"` // 管理员用户名
	Password    string `env:"MASTER_ADMIN_PASSWORD,required,notEmpty"` // 初始密码（要合密码规则，建出来时才用到）
	DisplayName string `env:"MASTER_ADMIN_DISPLAY_NAME"`               // 显示名称
}

// AIConfig AI 功能配置
// 角色分配即生效：Provider 有角色就使用，无角色就不使用
type AIConfig struct {
	// ToolTimeout 经 Agent 执行的工具等结果的上限（运行时与设置页「限制」卡都只认这里；须 > 0）
	ToolTimeout time.Duration `env:"MASTER_AI_TOOL_TIMEOUT" envDefault:"30s"`
	// MaxAutoInvestigations 自动深度调查同时最多几起，超出的排队（人点的不排队、不占名额；须 > 0）
	MaxAutoInvestigations int    `env:"MASTER_AI_MAX_AUTO_INVESTIGATIONS" envDefault:"3"`
	Seed                  AISeed // 种子配置：首次启动时自动创建 Provider

	BedrockRegion string `env:"MASTER_AI_BEDROCK_REGION" envDefault:"ap-northeast-1"` // AWS Bedrock 区域（所有 bedrock provider 共用）

	// GitHubPrivateRepos AI 的 GitHub 工具可读的私有仓库（owner/repo，逗号分隔）；空 = 只读公开仓库。
	// ⛔ 不要放存有凭据的仓库（如部署配置仓库）
	GitHubPrivateRepos CSVList `env:"MASTER_AI_GITHUB_PRIVATE_REPOS"`
}

// AISeed AI 种子配置
// 通过环境变量注入，首次启动时自动创建 AI Provider 并激活
// 已有 Provider 数据时跳过（不覆盖 Web UI 配置）
type AISeed struct {
	Provider string `env:"MASTER_AI_SEED_PROVIDER"` // 提供商类型: gemini / openai / anthropic / ollama；为空则不初始化
	Name     string `env:"MASTER_AI_SEED_NAME"`     // 显示名称
	APIKey   string `env:"MASTER_AI_SEED_API_KEY"`  // API Key（Ollama 可为空）
	Model    string `env:"MASTER_AI_SEED_MODEL"`    // 模型名称
	BaseURL  string `env:"MASTER_AI_SEED_BASE_URL"` // 自定义 API 地址（Ollama 使用）
}

// EventAlertConfig 旧的逐条 K8s 事件告警的配置。
// 是否开启不在这里：由通知策略里的 k8sEventAlertsEnabled 控制（设置页可改，默认关）
type EventAlertConfig struct {
	CheckInterval time.Duration `env:"MASTER_EVENT_ALERT_INTERVAL" envDefault:"30s"` // 轮询间隔
}

// LogConfig 日志配置
type LogConfig struct {
	Level  string `env:"MASTER_LOG_LEVEL" envDefault:"info"`  // 日志级别: debug / info / warn / error
	Format string `env:"MASTER_LOG_FORMAT" envDefault:"text"` // 日志格式: text / json
}

// GitHubConfig GitHub App 配置
type GitHubConfig struct {
	AppID          int64  `env:"GITHUB_APP_ID" envDefault:"0"`                                                // GitHub App ID
	AppSlug        string `env:"GITHUB_APP_SLUG"`                                                             // GitHub App URL slug (e.g. "atlhyper")
	PrivateKeyPath string `env:"GITHUB_PRIVATE_KEY_PATH"`                                                     // Private Key PEM 文件路径
	CallbackURL    string `env:"GITHUB_CALLBACK_URL" envDefault:"http://localhost:3000/auth/github/callback"` // App 安装回调 URL
}

// OIDCConfig 外部登录：一个标准的 OpenID Connect 服务（issuer 为空 = 关闭）
type OIDCConfig struct {
	Issuer       string `env:"MASTER_OIDC_ISSUER"`        // 它的发现文档里的 issuer，逐字节相同（末尾有没有斜杠也算）
	ClientID     string `env:"MASTER_OIDC_CLIENT_ID"`     // 在那边登记的 client_id
	ClientSecret string `env:"MASTER_OIDC_CLIENT_SECRET"` // 凭证：无默认值
	CookieSecret string `env:"MASTER_OIDC_COOKIE_SECRET"` // 凭证：登录往返的状态 cookie 的密钥（≥ 32 字节）
	// ProviderID 上游名，进回调地址 <MASTER_PUBLIC_URL>/api/v2/auth/federation/<上游名>/callback，也跟在第三方账号的名字后面；
	// 只能用小写字母、数字、- 与 _。改了就要去那边改登记的回调地址
	ProviderID  string `env:"MASTER_OIDC_PROVIDER_ID" envDefault:"sso"`
	DisplayName string `env:"MASTER_OIDC_DISPLAY_NAME" envDefault:"SSO"` // 登录按钮上的名字
	// IdentityKey 记在每个外部身份上的签发方，和那边给的编号一起认人；空 = Issuer。
	// 平时不用填。只有那边换了 issuer 的地址、而人和编号都没变时才填：填原来的 issuer，以前的账号照旧认得出来。⛔ 定了不能改
	IdentityKey string `env:"MASTER_OIDC_IDENTITY_KEY"`
	// AllowedEmails、AllowedDomains 逗号分隔：只许这些邮箱、这些域名（不含子域名）的人第一次登录建号，邮箱要那边说验证过。
	// 都不填 = 谁都能登录，新账号是 0 级。只管新来的人：已有账号的要挡在外面，在成员页停用他
	AllowedEmails  EmailList  `env:"MASTER_OIDC_ALLOWED_EMAILS"`
	AllowedDomains DomainList `env:"MASTER_OIDC_ALLOWED_DOMAINS"`
}

// Enabled 是否启用
func (c OIDCConfig) Enabled() bool { return c.Issuer != "" }

// IdentityIssuer 记在外部身份上的签发方：没单独填 IdentityKey 就是 Issuer，原样（末尾的斜杠也不动，已有的外部身份是按原样存的）
func (c OIDCConfig) IdentityIssuer() string { return cmp.Or(c.IdentityKey, c.Issuer) }

// AppConfig Master 顶层配置结构体
type AppConfig struct {
	Log        LogConfig
	Server     ServerConfig
	AgentSDK   AgentSDKConfig
	DataHub    DataHubConfig
	Database   DatabaseConfig
	Event      EventConfig
	EventAlert EventAlertConfig
	Timeout    TimeoutConfig
	AgentReads AgentReadsConfig
	JWT        JWTConfig
	Session    SessionConfig
	Encryption EncryptionConfig
	MCP        MCPConfig
	Telemetry  TelemetryConfig
	Admin      AdminConfig
	Bootstrap  ClusterBootstrapConfig
	AI         AIConfig
	GitHub     GitHubConfig
	OIDC       OIDCConfig
	TestTools  TestToolsConfig
}

// TestToolsConfig 测试工具名单（默认空 = 什么也不命中）：名单里命名空间的对象照常检测与展示，但不交给 AtlHyper 自己的 AI
// （对话、深度分析、后台摘要、复盘；MCP 不在此列），主体在其中的事件不自动调查、不自动起草复盘；
// 来源命中的 K8s 事件不落库、不通知、不交给 AI、检测不读；键命中注解前缀的注解不交给 AI（对象本身照常）
type TestToolsConfig struct {
	// Namespaces 逗号分隔的命名空间名，如 example-testing,example-tools
	Namespaces testtools.Namespaces `env:"MASTER_TESTTOOL_NAMESPACES"`
	// EventAPIPrefixes 逗号分隔的 API 组前缀（「API 组名/」），按 K8s 事件的 involvedObject.apiVersion 前缀比
	EventAPIPrefixes testtools.EventAPIPrefixes `env:"MASTER_TESTTOOL_EVENT_API_PREFIXES"`
	// AnnotationPrefixes 逗号分隔的注解键前缀（「前缀段/」或「前缀段/名字开头」）：测试工具写在目标对象上的注解，交给 AI 的对象上去掉这些键
	AnnotationPrefixes testtools.AnnotationPrefixes `env:"MASTER_TESTTOOL_ANNOTATION_PREFIXES"`
}

// List 名单本身
func (c TestToolsConfig) List() testtools.List {
	return testtools.List{Namespaces: c.Namespaces, EventAPIPrefixes: c.EventAPIPrefixes, AnnotationPrefixes: c.AnnotationPrefixes}
}

// GlobalConfig 全局配置实例
var GlobalConfig AppConfig
