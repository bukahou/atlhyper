// atlhyper_master_v2/config/loader.go
// 配置加载：变量名、默认值、必填见 types.go 的字段标签
package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"

	"AtlHyper/common/logger"
)

var log = logger.Module("Config")

// oidcCookieSecretMinBytes 外部登录的状态 cookie 密钥的最短长度
const oidcCookieSecretMinBytes = 32

// jwtSecretMinBytes 访问令牌签名密钥的最短长度（HS256 的密钥不短于哈希输出的 32 字节）
const jwtSecretMinBytes = 32

// 登录三个期限的取值范围：访问令牌短（每个请求都核对会话，令牌长短不影响作废的时效，只影响刷新的频率）；
// 闲置不短于 10 分钟（短于此，看一页的工夫就被踢出）；最长不超过一年
const (
	sessionAccessTTLMin   = time.Minute
	sessionAccessTTLMax   = time.Hour
	sessionIdleTimeoutMin = 10 * time.Minute
	sessionMaxLifetimeMax = 365 * 24 * time.Hour
)

// encryptionKeyMinBytes 凭据加密密钥的最短长度（与 Cookie 签名密钥同一条线）
const encryptionKeyMinBytes = 32

// Load 从环境变量读取配置。
// 格式写错、必填缺失都返回错误并指出变量名，⛔ 不静默用默认值；为空的变量按未设置处理（取默认值；发件设置的几项例外，见 checkSMTPComplete）。
func Load() (AppConfig, error) {
	cfg, err := env.ParseAs[AppConfig]()
	if err != nil {
		return AppConfig{}, withEnvKeys(err, reflect.TypeFor[AppConfig](), "")
	}
	environ := env.ToMap(os.Environ())
	if err := cfg.OIDC.readProviders(environ); err != nil {
		return AppConfig{}, err
	}
	if err := checkSMTPComplete(environ); err != nil {
		return AppConfig{}, err
	}
	cfg.Bootstrap, cfg.SMTP = cfg.Bootstrap.trimmed(), cfg.SMTP.trimmed()
	if err := cfg.validate(); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// LoadDatabase 只读数据库这一组配置（备份与还原命令用）：不要求主控启动时必填的密钥等，
// 临时起一个容器还原时不用带上它们
func LoadDatabase() (DatabaseConfig, error) {
	cfg, err := env.ParseAs[DatabaseConfig]()
	if err != nil {
		return DatabaseConfig{}, withEnvKeys(err, reflect.TypeFor[AppConfig](), "")
	}
	return cfg, nil
}

// AccountRecovery 给本地账号发设定码的子命令要的几组配置
type AccountRecovery struct {
	Database   DatabaseConfig
	Encryption EncryptionConfig
	// PublicURL 见 ServerConfig.PublicURL
	PublicURL string `env:"MASTER_PUBLIC_URL"`
}

// LoadAccountRecovery 只读发设定码要的几组：库在哪、从哪把根密钥派生（要与主控用的是同一把）、地址的开头
func LoadAccountRecovery() (AccountRecovery, error) {
	cfg, err := env.ParseAs[AccountRecovery]()
	if err != nil {
		return AccountRecovery{}, withEnvKeys(err, reflect.TypeFor[AppConfig](), "")
	}
	if len(cfg.Encryption.Key) < encryptionKeyMinBytes {
		return AccountRecovery{}, fmt.Errorf("MASTER_ENCRYPTION_KEY: 过短（需 ≥ %d 字节）", encryptionKeyMinBytes)
	}
	return cfg, nil
}

// LoadConfig 加载配置到 GlobalConfig；配置无效时记日志并退出（启动入口用）
func LoadConfig() {
	cfg, err := Load()
	if err != nil {
		log.Error("配置无效", "err", err)
		os.Exit(1)
	}
	GlobalConfig = cfg
	warnRetiredVariables()
	log.Info("Master 配置加载完成",
		"gatewayPort", cfg.Server.GatewayPort,
		"agentSDKPort", cfg.Server.AgentSDKPort,
		"dbType", cfg.Database.Type,
		"admin", cfg.Admin.Username,
		"externalLogins", len(cfg.OIDC.Providers()),
		"mcp", cfg.MCP.Enabled,
		"sessionAccessTTL", cfg.Session.AccessTTL.String(),
		"sessionIdleTimeout", cfg.Session.IdleTimeout.String(),
		"sessionMaxLifetime", cfg.Session.MaxLifetime.String())
	// 名单本身（不是凭据）：空时写「空」，配了就能在启动日志里核对生效的是哪几项
	log.Info("测试工具名单", "namespaces", listText(cfg.TestTools.Namespaces), "eventApiPrefixes", listText(cfg.TestTools.EventAPIPrefixes),
		"annotationPrefixes", listText(cfg.TestTools.AnnotationPrefixes))
}

const (
	retiredMCPPort  = "MCP 入口现在在网页的端口上，用 MASTER_MCP_ENABLED=true 打开，地址是 MASTER_PUBLIC_URL 加上 /mcp"
	retiredMCPOAuth = "MCP 入口不再用外部的授权服务器，由本系统自己签令牌；以前经它连着的程序要重新连一次"
	retiredAllowed  = "谁能进来只看成员名单（设置 → 成员）：把他的邮箱加进去"
)

// retiredVariables 不再读的变量 → 现在怎么做；还填着时启动日志里说一句
var retiredVariables = map[string]string{
	"MASTER_OIDC_ALLOWED_EMAILS":     retiredAllowed,
	"MASTER_OIDC_ALLOWED_DOMAINS":    retiredAllowed,
	"MASTER_OIDC_REDIRECT_URL":       "回调地址由 MASTER_PUBLIC_URL 与上游名（MASTER_OIDC_PROVIDER_ID，或 MASTER_OIDC_PROVIDERS 里的）算出",
	"MASTER_OIDC_COOKIE_SECURE":      "由 MASTER_PUBLIC_URL 是不是 https 决定",
	"MASTER_DATAHUB_EVENT_RETENTION": "库里的 K8s 事件留多久由 MASTER_EVENT_RETENTION_DAYS 定，内存里只有最近一份快照里的",
	"GITHUB_CALLBACK_URL":            "回调地址在 GitHub 上那个 App 自己的设置里填：网页地址加上 /auth/github/callback",
	"MASTER_MCP_PORT":                retiredMCPPort,
	"MASTER_MCP_OAUTH_ISSUER":        retiredMCPOAuth,
	"MASTER_MCP_OAUTH_JWKS_URL":      retiredMCPOAuth,
	"MASTER_MCP_OAUTH_RESOURCE":      retiredMCPOAuth,
}

func warnRetiredVariables() {
	for _, name := range slices.Sorted(maps.Keys(retiredVariables)) {
		if os.Getenv(name) != "" {
			log.Warn("这个变量不再起作用，可以去掉", "variable", name, "now", retiredVariables[name])
		}
	}
}

// listText 名单写进日志的样子：空为「空」
func listText(items []string) string {
	if len(items) == 0 {
		return "空"
	}
	return strings.Join(items, ",")
}

// validate 取值范围与跨字段的校验（单个字段的必填已由标签声明）
func (c AppConfig) validate() error {
	var errs []error
	if len(c.JWT.SecretKey) < jwtSecretMinBytes {
		errs = append(errs, fmt.Errorf("MASTER_JWT_SECRET: 过短（需 ≥ %d 字节）", jwtSecretMinBytes))
	}
	if len(c.Encryption.Key) < encryptionKeyMinBytes {
		errs = append(errs, fmt.Errorf("MASTER_ENCRYPTION_KEY: 过短（需 ≥ %d 字节）", encryptionKeyMinBytes))
	}
	if c.AI.ToolTimeout <= 0 {
		errs = append(errs, fmt.Errorf("MASTER_AI_TOOL_TIMEOUT: 须大于 0（工具等结果的上限）"))
	}
	if c.AI.MaxAutoInvestigations <= 0 {
		errs = append(errs, fmt.Errorf("MASTER_AI_MAX_AUTO_INVESTIGATIONS: 须大于 0（自动调查同时最多几起）"))
	}
	for key, n := range map[string]int{"MASTER_AGENT_PARALLEL_PAGE_QUERIES": c.AgentReads.PageQueries, "MASTER_AGENT_PARALLEL_AI_QUERIES": c.AgentReads.AIQueries} {
		if n < 1 || n > maxAgentReads {
			errs = append(errs, fmt.Errorf("%s: 须在 1 到 %d 之间（只读指令同时跑几条）", key, maxAgentReads))
		}
	}
	errs = append(errs, c.Session.validate()...)
	errs = append(errs, c.MCP.validate(c.Server.PublicURL))
	errs = append(errs, c.Bootstrap.validate()...)
	errs = append(errs, c.OIDC.validate(c.Server.PublicURL)...)
	return errors.Join(errs...)
}

// validate 登录三个期限：各自的范围，且访问令牌 < 闲置 ≤ 最长
func (s SessionConfig) validate() []error {
	var errs []error
	if s.AccessTTL < sessionAccessTTLMin || s.AccessTTL > sessionAccessTTLMax {
		errs = append(errs, fmt.Errorf("MASTER_SESSION_ACCESS_TTL: 须在 %s 到 %s 之间，实际 %s", sessionAccessTTLMin, sessionAccessTTLMax, s.AccessTTL))
	}
	if s.MaxLifetime <= 0 || s.MaxLifetime > sessionMaxLifetimeMax {
		errs = append(errs, fmt.Errorf("MASTER_SESSION_MAX_LIFETIME: 须大于 0、不超过 %s，实际 %s", sessionMaxLifetimeMax, s.MaxLifetime))
	}
	if s.IdleTimeout < sessionIdleTimeoutMin || s.IdleTimeout > s.MaxLifetime {
		errs = append(errs, fmt.Errorf("MASTER_SESSION_IDLE_TIMEOUT: 须不短于 %s、不超过 MASTER_SESSION_MAX_LIFETIME（%s），实际 %s", sessionIdleTimeoutMin, s.MaxLifetime, s.IdleTimeout))
	}
	if s.AccessTTL >= s.IdleTimeout {
		errs = append(errs, fmt.Errorf("MASTER_SESSION_ACCESS_TTL: 须短于 MASTER_SESSION_IDLE_TIMEOUT（%s），实际 %s", s.IdleTimeout, s.AccessTTL))
	}
	return errs
}

// withEnvKeys 解析错误只带 Go 字段名，换成运维认得的环境变量名：在 t 的标签里找，前面加上 prefix
func withEnvKeys(err error, t reflect.Type, prefix string) error {
	var agg env.AggregateError
	if !errors.As(err, &agg) {
		return err
	}
	keys := map[string][]string{}
	envKeysByField(t, prefix, keys)
	out := make([]error, 0, len(agg.Errors))
	for _, e := range agg.Errors {
		var pe env.ParseError
		if errors.As(e, &pe) && len(keys[pe.Name]) > 0 {
			out = append(out, fmt.Errorf("%s: 格式不对: %w", strings.Join(keys[pe.Name], " / "), pe.Err))
			continue
		}
		out = append(out, e)
	}
	return errors.Join(out...)
}

func envKeysByField(t reflect.Type, prefix string, out map[string][]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Type.Kind() == reflect.Struct && f.Tag.Get("env") == "" && f.Type.PkgPath() == t.PkgPath() {
			envKeysByField(f.Type, prefix, out)
			continue
		}
		if key, _, _ := strings.Cut(f.Tag.Get("env"), ","); key != "" {
			out[f.Name] = append(out[f.Name], prefix+key)
		}
	}
}

// CSVList 逗号分隔的列表：去掉每项两侧空白、丢掉空项
type CSVList []string

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用）
func (l *CSVList) UnmarshalText(text []byte) error {
	parts := strings.Split(string(text), ",")
	items := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			items = append(items, p)
		}
	}
	*l = items
	return nil
}
