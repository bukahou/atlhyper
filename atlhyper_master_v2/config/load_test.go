package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/common/logger/loggertest"
)

// clearEnv 清掉本进程里与主控配置有关的变量（开发机的终端会预先加载这些变量）
func clearEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "MASTER_") || strings.HasPrefix(key, "GITHUB_") {
			t.Setenv(key, "")
			os.Unsetenv(key)
		}
	}
}

// testJWTSecret 测试用占位 JWT 密钥（⛔ 不是真实密钥；≥ 32 字节）
const testJWTSecret = "jwt-secret-placeholder-not-real-0123456789"

// testEncryptionKey 测试用占位加密密钥（⛔ 不是真实密钥；≥ 32 字节）
const testEncryptionKey = "encryption-key-placeholder-not-real-0123456789"

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("MASTER_JWT_SECRET", testJWTSecret)
	t.Setenv("MASTER_ENCRYPTION_KEY", testEncryptionKey)
	t.Setenv("MASTER_ADMIN_USERNAME", "admin-placeholder")
	t.Setenv("MASTER_ADMIN_PASSWORD", "password-placeholder")
}

func mustLoad(t *testing.T) AppConfig {
	t.Helper()
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

// 只给必填项时，每个配置项取到的默认值（变量名与默认值改造前后都不变）
func TestLoad_Defaults(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	c := mustLoad(t)

	checks := []struct {
		name      string
		got, want any
	}{
		{"Log.Level", c.Log.Level, "info"},
		{"Log.Format", c.Log.Format, "text"},
		{"Server.GatewayPort", c.Server.GatewayPort, 8080},
		{"Server.AgentSDKPort", c.Server.AgentSDKPort, 8081},
		{"Server.PublicURL", c.Server.PublicURL, ""},
		{"Server.Timezone", c.Server.Timezone, "UTC"},
		{"Server.ClientIPHeader", c.Server.ClientIPHeader, ""},
		{"Server.MaxRequestBodyBytes", c.Server.MaxRequestBodyBytes(), int64(1024 << 10)},
		{"Server.RateLimitPerMinute", c.Server.RateLimitPerMinute, 3000},
		{"Server.LoginRateLimitPerMinute", c.Server.LoginRateLimitPerMinute, 20},
		{"AgentSDK.AuthMode", c.AgentSDK.AuthMode, "enforce"},
		{"AgentSDK.MaxSnapshotMB", c.AgentSDK.MaxSnapshotMB, 256},
		{"DataHub.EventRetention", c.DataHub.EventRetention, 30 * time.Minute},
		{"DataHub.HeartbeatExpire", c.DataHub.HeartbeatExpire, 45 * time.Second},
		{"DataHub.SnapshotRetention", c.DataHub.SnapshotRetention, 15 * time.Minute},
		{"Database.Type", c.Database.Type, "sqlite"},
		{"Database.Path", c.Database.Path, DefaultDBPath},
		{"Database.CommandHistoryRetention", c.Database.CommandHistoryRetention, 2160 * time.Hour},
		{"Database.AuditRetention", c.Database.AuditRetention, 4320 * time.Hour},
		{"Database.AIOpsIncidentRetention", c.Database.AIOpsIncidentRetention, 4320 * time.Hour},
		{"Database.AIReportRetention", c.Database.AIReportRetention, 4320 * time.Hour},
		{"Database.AIToolResultRetention", c.Database.AIToolResultRetention, 720 * time.Hour},
		{"Event.RetentionDays", c.Event.RetentionDays, 30},
		{"Event.MaxCount", c.Event.MaxCount, 100000},
		{"Event.CleanupInterval", c.Event.CleanupInterval, time.Hour},
		{"EventAlert.CheckInterval", c.EventAlert.CheckInterval, 30 * time.Second},
		{"Timeout.CommandPoll", c.Timeout.CommandPoll, 60 * time.Second},
		{"JWT.SecretKey", c.JWT.SecretKey, testJWTSecret},
		{"Encryption.Key", c.Encryption.Key, testEncryptionKey},
		{"Encryption.PreviousKeys", len(c.Encryption.PreviousKeys), 0},
		{"Session.AccessTTL", c.Session.AccessTTL, 15 * time.Minute},
		{"Session.IdleTimeout", c.Session.IdleTimeout, 7 * 24 * time.Hour},
		{"Session.MaxLifetime", c.Session.MaxLifetime, 30 * 24 * time.Hour},
		{"MCP.Port", c.MCP.Port, 0},
		{"MCP.RateLimitPerMinute", c.MCP.RateLimitPerMinute, 120},
		{"MCP.MaxResultChars", c.MCP.MaxResultChars, 20000},
		{"Telemetry.OTLPEndpoint", c.Telemetry.OTLPEndpoint, ""},
		{"Telemetry.ServiceName", c.Telemetry.ServiceName, "atlhyper-controller"},
		{"Telemetry.PodNamespace", c.Telemetry.PodNamespace, ""},
		{"Admin.Username", c.Admin.Username, "admin-placeholder"},
		{"Admin.Password", c.Admin.Password, "password-placeholder"},
		{"Admin.DisplayName", c.Admin.DisplayName, ""},
		{"AI.ToolTimeout", c.AI.ToolTimeout, 30 * time.Second},
		{"AI.BedrockRegion", c.AI.BedrockRegion, "ap-northeast-1"},
		{"AI.GitHubPrivateRepos", len(c.AI.GitHubPrivateRepos), 0},
		{"AI.Seed", c.AI.Seed, AISeed{}},
		{"GitHub.AppID", c.GitHub.AppID, int64(0)},
		{"GitHub.AppSlug", c.GitHub.AppSlug, ""},
		{"GitHub.PrivateKeyPath", c.GitHub.PrivateKeyPath, ""},
		{"GitHub.CallbackURL", c.GitHub.CallbackURL, "http://localhost:3000/auth/github/callback"},
		{"OIDC.Issuer", c.OIDC.Issuer, ""},
		{"OIDC.ProviderID", c.OIDC.ProviderID, "sso"},
		{"OIDC.IdentityKey", c.OIDC.IdentityKey, ""},
		{"OIDC.AllowedEmails", len(c.OIDC.AllowedEmails) + len(c.OIDC.AllowedDomains), 0},
		{"OIDC.DisplayName", c.OIDC.DisplayName, "SSO"},
	}
	for _, ck := range checks {
		if !reflect.DeepEqual(ck.got, ck.want) {
			t.Errorf("%s = %#v, want %#v", ck.name, ck.got, ck.want)
		}
	}
}

// 每个变量名都接上了：给一个非默认值，读出来就是它（防字段标签写错名字）
func TestLoad_EnvOverrides(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	env := map[string]string{
		"MASTER_LOG_LEVEL": "debug", "MASTER_LOG_FORMAT": "json",
		"MASTER_GATEWAY_PORT": "9090", "MASTER_AGENTSDK_PORT": "9091",
		"MASTER_PUBLIC_URL": "https://atlhyper.example.com", "MASTER_TIMEZONE": "Asia/Tokyo",
		"MASTER_GATEWAY_CLIENT_IP_HEADER": "X-Real-IP", "MASTER_GATEWAY_MAX_BODY_KB": "64",
		"MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE": "100", "MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE": "5",
		"MASTER_AGENT_AUTH_MODE": "enforce", "MASTER_AGENTSDK_MAX_SNAPSHOT_MB": "64",
		"MASTER_DATAHUB_EVENT_RETENTION": "5m", "MASTER_DATAHUB_HEARTBEAT_EXPIRE": "1m", "MASTER_DATAHUB_SNAPSHOT_RETENTION": "2m",
		"MASTER_DB_TYPE": "sqlite", "MASTER_DB_PATH": "/data/master.db",
		"MASTER_COMMAND_HISTORY_RETENTION": "1h", "MASTER_AUDIT_RETENTION": "2h",
		"MASTER_AIOPS_INCIDENT_RETENTION": "3h", "MASTER_AI_REPORT_RETENTION": "4h", "MASTER_AI_TOOL_RESULT_RETENTION": "5h",
		"MASTER_AI_CONVERSATION_RETENTION": "6h",
		"MASTER_EVENT_RETENTION_DAYS":      "7", "MASTER_EVENT_MAX_COUNT": "500", "MASTER_EVENT_CLEANUP_INTERVAL": "10m",
		"MASTER_EVENT_ALERT_INTERVAL": "11s", "MASTER_TIMEOUT_COMMAND_POLL": "12s",
		"MASTER_AGENT_PARALLEL_PAGE_QUERIES": "3", "MASTER_AGENT_PARALLEL_AI_QUERIES": "1",
		"MASTER_SESSION_ACCESS_TTL": "13m", "MASTER_SESSION_IDLE_TIMEOUT": "48h", "MASTER_SESSION_MAX_LIFETIME": "240h",
		"MASTER_ADMIN_DISPLAY_NAME": "Ops",
		"MASTER_AI_TOOL_TIMEOUT":    "14s", "MASTER_AI_MAX_AUTO_INVESTIGATIONS": "5", "MASTER_AI_BEDROCK_REGION": "us-east-1",
		"MASTER_AI_GITHUB_PRIVATE_REPOS": "example-org/a, example-org/b",
		"MASTER_AI_SEED_PROVIDER":        "ollama", "MASTER_AI_SEED_NAME": "local", "MASTER_AI_SEED_API_KEY": "key-placeholder",
		"MASTER_AI_SEED_MODEL": "m", "MASTER_AI_SEED_BASE_URL": "http://ollama.example.com",
		"GITHUB_APP_ID": "42", "GITHUB_APP_SLUG": "slug", "GITHUB_PRIVATE_KEY_PATH": "/k.pem",
		"GITHUB_CALLBACK_URL": "https://example.com/cb",
		"MASTER_OIDC_ISSUER":  "https://id.example.com", "MASTER_OIDC_CLIENT_ID": "cid",
		"MASTER_OIDC_CLIENT_SECRET": "secret-placeholder", "MASTER_OIDC_COOKIE_SECRET": "cookie-secret-placeholder-32-bytes-long",
		"MASTER_OIDC_PROVIDER_ID": "example", "MASTER_OIDC_DISPLAY_NAME": "Example ID", "MASTER_OIDC_IDENTITY_KEY": "https://old.example.com/",
		"MASTER_OIDC_ALLOWED_EMAILS": " Alice@Example.com, bob@example.org ,", "MASTER_OIDC_ALLOWED_DOMAINS": "Example.NET",
		"MASTER_MCP_PORT": "8090", "MASTER_MCP_RATE_LIMIT_PER_MINUTE": "30", "MASTER_MCP_MAX_RESULT_CHARS": "5000",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector.example.com:4317", "OTEL_SERVICE_NAME": "atlhyper-test",
		"POD_NAMESPACE": "atlhyper-qa", "POD_NAME": "atlhyper-controller-0",
		"MASTER_ENCRYPTION_PREVIOUS_KEYS":         "old-key-placeholder-a, old-key-placeholder-b",
		"MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE": "0123456789abcdef",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	c := mustLoad(t)
	want := map[string][2]any{
		"MASTER_LOG_LEVEL":                           {c.Log.Level, "debug"},
		"OTEL_EXPORTER_OTLP_ENDPOINT":                {c.Telemetry.OTLPEndpoint, "http://collector.example.com:4317"},
		"OTEL_SERVICE_NAME":                          {c.Telemetry.ServiceName, "atlhyper-test"},
		"POD_NAMESPACE":                              {c.Telemetry.PodNamespace, "atlhyper-qa"},
		"POD_NAME":                                   {c.Telemetry.PodName, "atlhyper-controller-0"},
		"MASTER_LOG_FORMAT":                          {c.Log.Format, "json"},
		"MASTER_GATEWAY_PORT":                        {c.Server.GatewayPort, 9090},
		"MASTER_AGENTSDK_PORT":                       {c.Server.AgentSDKPort, 9091},
		"MASTER_PUBLIC_URL":                          {c.Server.PublicURL, "https://atlhyper.example.com"},
		"MASTER_TIMEZONE":                            {c.Server.Timezone, "Asia/Tokyo"},
		"MASTER_GATEWAY_CLIENT_IP_HEADER":            {c.Server.ClientIPHeader, "X-Real-IP"},
		"MASTER_GATEWAY_MAX_BODY_KB":                 {c.Server.MaxRequestBodyBytes(), int64(64 << 10)},
		"MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE":       {c.Server.RateLimitPerMinute, 100},
		"MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE": {c.Server.LoginRateLimitPerMinute, 5},
		"MASTER_AGENT_AUTH_MODE":                     {c.AgentSDK.AuthMode, "enforce"},
		"MASTER_AGENTSDK_MAX_SNAPSHOT_MB":            {c.AgentSDK.MaxSnapshotMB, 64},
		"MASTER_DATAHUB_EVENT_RETENTION":             {c.DataHub.EventRetention, 5 * time.Minute},
		"MASTER_DATAHUB_HEARTBEAT_EXPIRE":            {c.DataHub.HeartbeatExpire, time.Minute},
		"MASTER_DATAHUB_SNAPSHOT_RETENTION":          {c.DataHub.SnapshotRetention, 2 * time.Minute},
		"MASTER_DB_PATH":                             {c.Database.Path, "/data/master.db"},
		"MASTER_COMMAND_HISTORY_RETENTION":           {c.Database.CommandHistoryRetention, time.Hour},
		"MASTER_AUDIT_RETENTION":                     {c.Database.AuditRetention, 2 * time.Hour},
		"MASTER_AIOPS_INCIDENT_RETENTION":            {c.Database.AIOpsIncidentRetention, 3 * time.Hour},
		"MASTER_AI_REPORT_RETENTION":                 {c.Database.AIReportRetention, 4 * time.Hour},
		"MASTER_AI_TOOL_RESULT_RETENTION":            {c.Database.AIToolResultRetention, 5 * time.Hour},
		"MASTER_AI_CONVERSATION_RETENTION":           {c.Database.AIConversationRetention, 6 * time.Hour},
		"MASTER_EVENT_RETENTION_DAYS":                {c.Event.RetentionDays, 7},
		"MASTER_EVENT_MAX_COUNT":                     {c.Event.MaxCount, 500},
		"MASTER_EVENT_CLEANUP_INTERVAL":              {c.Event.CleanupInterval, 10 * time.Minute},
		"MASTER_EVENT_ALERT_INTERVAL":                {c.EventAlert.CheckInterval, 11 * time.Second},
		"MASTER_TIMEOUT_COMMAND_POLL":                {c.Timeout.CommandPoll, 12 * time.Second},
		"MASTER_AGENT_PARALLEL_*":                    {c.AgentReads, AgentReadsConfig{PageQueries: 3, AIQueries: 1}},
		"MASTER_SESSION_*":                           {c.Session, SessionConfig{AccessTTL: 13 * time.Minute, IdleTimeout: 48 * time.Hour, MaxLifetime: 240 * time.Hour}},
		"MASTER_ADMIN_DISPLAY_NAME":                  {c.Admin.DisplayName, "Ops"},
		"MASTER_AI_TOOL_TIMEOUT":                     {c.AI.ToolTimeout, 14 * time.Second},
		"MASTER_AI_MAX_AUTO_INVESTIGATIONS":          {c.AI.MaxAutoInvestigations, 5},
		"MASTER_AI_BEDROCK_REGION":                   {c.AI.BedrockRegion, "us-east-1"},
		"MASTER_AI_GITHUB_PRIVATE_REPOS":             {[]string(c.AI.GitHubPrivateRepos), []string{"example-org/a", "example-org/b"}},
		"MASTER_AI_SEED_*":                           {c.AI.Seed, AISeed{Provider: "ollama", Name: "local", APIKey: "key-placeholder", Model: "m", BaseURL: "http://ollama.example.com"}},
		"MASTER_MCP_*":                               {c.MCP, MCPConfig{Port: 8090, RateLimitPerMinute: 30, MaxResultChars: 5000}},
		"MASTER_ENCRYPTION_PREVIOUS_KEYS":            {[]string(c.Encryption.PreviousKeys), []string{"old-key-placeholder-a", "old-key-placeholder-b"}},
		"MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE":    {c.Encryption.DiscardUndecryptable, "0123456789abcdef"},
		"GITHUB_APP_ID":                              {c.GitHub.AppID, int64(42)},
		"GITHUB_APP_SLUG":                            {c.GitHub.AppSlug, "slug"},
		"GITHUB_PRIVATE_KEY_PATH":                    {c.GitHub.PrivateKeyPath, "/k.pem"},
		"GITHUB_CALLBACK_URL":                        {c.GitHub.CallbackURL, "https://example.com/cb"},
		"MASTER_OIDC_*": {c.OIDC, OIDCConfig{Issuer: "https://id.example.com", ClientID: "cid", ClientSecret: "secret-placeholder",
			CookieSecret: "cookie-secret-placeholder-32-bytes-long", ProviderID: "example", DisplayName: "Example ID", IdentityKey: "https://old.example.com/",
			AllowedEmails: EmailList{"alice@example.com", "bob@example.org"}, AllowedDomains: DomainList{"example.net"}}},
	}
	for name, pair := range want {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s: got %#v, want %#v", name, pair[0], pair[1])
		}
	}
}

// 格式写错 / 必填缺失：返回错误并指出变量名，⛔ 不静默用默认值
func TestLoad_InvalidValuesFail(t *testing.T) {
	cases := map[string]map[string]string{
		"MASTER_GATEWAY_PORT":                {"MASTER_GATEWAY_PORT": "80a"},
		"MASTER_TIMEOUT_COMMAND_POLL":        {"MASTER_TIMEOUT_COMMAND_POLL": "60"},
		"MASTER_AGENT_PARALLEL_PAGE_QUERIES": {"MASTER_AGENT_PARALLEL_PAGE_QUERIES": "0"},
		"MASTER_AGENT_PARALLEL_AI_QUERIES":   {"MASTER_AGENT_PARALLEL_AI_QUERIES": "9"},
		// 允许名单写了却读不出来：⛔ 不当成没填（没填 = 谁都能登录）
		"MASTER_OIDC_ALLOWED_EMAILS":        {"MASTER_OIDC_ALLOWED_EMAILS": " , "},
		"MASTER_OIDC_ALLOWED_DOMAINS":       {"MASTER_OIDC_ALLOWED_DOMAINS": "@example.com"},
		"MASTER_JWT_SECRET":                 {"MASTER_JWT_SECRET": ""},
		"MASTER_ENCRYPTION_KEY":             {"MASTER_ENCRYPTION_KEY": ""},
		"MASTER_ADMIN_PASSWORD":             {"MASTER_ADMIN_PASSWORD": ""},
		"MASTER_AI_TOOL_TIMEOUT":            {"MASTER_AI_TOOL_TIMEOUT": "0s"},
		"MASTER_AI_MAX_AUTO_INVESTIGATIONS": {"MASTER_AI_MAX_AUTO_INVESTIGATIONS": "0"},
		// 登录的三个期限：格式写错、超出范围、互相矛盾都启动失败
		"MASTER_SESSION_ACCESS_TTL":   {"MASTER_SESSION_ACCESS_TTL": "15"},
		"MASTER_SESSION_IDLE_TIMEOUT": {"MASTER_SESSION_IDLE_TIMEOUT": "7d"},
		"MASTER_SESSION_MAX_LIFETIME": {"MASTER_SESSION_MAX_LIFETIME": "-1h"},
	}
	for key, env := range cases {
		t.Run(key, func(t *testing.T) {
			clearEnv(t)
			setRequired(t)
			for k, v := range env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("应返回指出 %s 的错误，实际 %v", key, err)
			}
		})
	}
}

// 启用外部登录时凭证类配置与对外地址必填，Cookie 密钥至少 32 字节
func TestLoad_ExternalLoginRequires(t *testing.T) {
	complete := map[string]string{
		"MASTER_OIDC_ISSUER": "https://id.example.com", "MASTER_OIDC_CLIENT_ID": "cid", "MASTER_OIDC_CLIENT_SECRET": "secret-placeholder",
		"MASTER_OIDC_COOKIE_SECRET": "cookie-secret-placeholder-32-bytes-long", "MASTER_PUBLIC_URL": "https://atlhyper.example.com",
	}
	load := func(name, value string) error {
		clearEnv(t)
		setRequired(t)
		for k, v := range complete {
			t.Setenv(k, v)
		}
		if name != "" {
			t.Setenv(name, value)
		}
		_, err := Load()
		return err
	}
	if err := load("", ""); err != nil {
		t.Fatalf("都填了应能启动：%v", err)
	}
	for name, value := range map[string]string{
		"MASTER_OIDC_CLIENT_ID": "", "MASTER_OIDC_CLIENT_SECRET": "", "MASTER_PUBLIC_URL": "", "MASTER_OIDC_COOKIE_SECRET": "too-short",
	} {
		if err := load(name, value); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s = %q：应启动失败并指出它，实际 %v", name, value, err)
		}
	}
}

// 不再读的两个变量还填着：照常启动，日志里各说一句现在怎么做
func TestLoadConfig_MentionsRetiredVariables(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	previous := GlobalConfig
	t.Cleanup(func() { GlobalConfig = previous })
	_, records := loggertest.CaptureExport(t)
	LoadConfig()
	if got := records.String(); strings.Contains(got, "MASTER_OIDC_REDIRECT_URL") {
		t.Errorf("没填时不该提：%s", got)
	}
	t.Setenv("MASTER_OIDC_REDIRECT_URL", "https://atlhyper.example.com/old")
	t.Setenv("MASTER_OIDC_COOKIE_SECURE", "false")
	LoadConfig()
	for _, want := range []string{"MASTER_OIDC_REDIRECT_URL", "MASTER_OIDC_PROVIDER_ID", "MASTER_OIDC_COOKIE_SECURE"} {
		if !strings.Contains(records.String(), want) {
			t.Errorf("日志里应提到 %s：%s", want, records.String())
		}
	}
	if strings.Contains(records.String(), "/old") {
		t.Error("只写变量名，不写它的值")
	}
}

// JWT 签名密钥是凭证：至少 32 字节，过短时启动失败并指出变量名；正好 32 字节可以启动
func TestLoad_JWTSecretMinLength(t *testing.T) {
	cases := []struct {
		secret string
		fail   bool
	}{
		{strings.Repeat("x", 31), true},
		{"too-short-placeholder", true},
		{strings.Repeat("x", 32), false},
	}
	for _, c := range cases {
		clearEnv(t)
		setRequired(t)
		t.Setenv("MASTER_JWT_SECRET", c.secret)
		_, err := Load()
		if c.fail && (err == nil || !strings.Contains(err.Error(), "MASTER_JWT_SECRET")) {
			t.Errorf("%d 字节的 JWT 密钥应失败并指出 MASTER_JWT_SECRET：%v", len(c.secret), err)
		}
		if !c.fail && err != nil {
			t.Errorf("%d 字节的 JWT 密钥应能启动：%v", len(c.secret), err)
		}
	}
}

// 登录的三个期限：取值范围与相互关系（访问令牌 < 闲置 ≤ 最长），不合时启动失败并指出变量名
func TestLoad_SessionLimits(t *testing.T) {
	cases := []struct {
		env  map[string]string
		key  string
		fail bool
	}{
		{map[string]string{"MASTER_SESSION_ACCESS_TTL": "30s"}, "MASTER_SESSION_ACCESS_TTL", true},
		{map[string]string{"MASTER_SESSION_ACCESS_TTL": "2h"}, "MASTER_SESSION_ACCESS_TTL", true},
		{map[string]string{"MASTER_SESSION_IDLE_TIMEOUT": "5m"}, "MASTER_SESSION_IDLE_TIMEOUT", true},
		{map[string]string{"MASTER_SESSION_IDLE_TIMEOUT": "800h", "MASTER_SESSION_MAX_LIFETIME": "720h"}, "MASTER_SESSION_IDLE_TIMEOUT", true},
		{map[string]string{"MASTER_SESSION_MAX_LIFETIME": "9000h"}, "MASTER_SESSION_MAX_LIFETIME", true},
		{map[string]string{"MASTER_SESSION_ACCESS_TTL": "1h", "MASTER_SESSION_IDLE_TIMEOUT": "1h", "MASTER_SESSION_MAX_LIFETIME": "1h"}, "MASTER_SESSION_ACCESS_TTL", true},
		{map[string]string{"MASTER_SESSION_ACCESS_TTL": "5m", "MASTER_SESSION_IDLE_TIMEOUT": "12h", "MASTER_SESSION_MAX_LIFETIME": "12h"}, "", false},
	}
	for _, c := range cases {
		clearEnv(t)
		setRequired(t)
		for k, v := range c.env {
			t.Setenv(k, v)
		}
		_, err := Load()
		if c.fail && (err == nil || !strings.Contains(err.Error(), c.key)) {
			t.Errorf("%v 应失败并指出 %s：%v", c.env, c.key, err)
		}
		if !c.fail && err != nil {
			t.Errorf("%v 应能启动：%v", c.env, err)
		}
	}
}

// 加密密钥是凭证：至少 32 字节，过短时启动失败并指出变量名
func TestLoad_EncryptionKeyTooShortFails(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	t.Setenv("MASTER_ENCRYPTION_KEY", "too-short-placeholder")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MASTER_ENCRYPTION_KEY") {
		t.Fatalf("加密密钥过短应失败，实际 %v", err)
	}
}

// testMCPOAuth MCP 入口当资源服务器的三项（占位地址）
var testMCPOAuth = map[string]string{
	"MASTER_MCP_PORT":           "8090",
	"MASTER_MCP_OAUTH_ISSUER":   "https://id.example.com",
	"MASTER_MCP_OAUTH_JWKS_URL": "https://id.example.com/jwks",
	"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/mcp",
}

// 三项都不配 = 关闭；三项都配且合法 = 开启，值原样取到
func TestLoad_MCPOAuth(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	if c := mustLoad(t); c.MCP.OAuth.Enabled() {
		t.Fatalf("三项都不配时应关闭：%+v", c.MCP.OAuth)
	}
	for k, v := range testMCPOAuth {
		t.Setenv(k, v)
	}
	c := mustLoad(t)
	want := MCPOAuthConfig{Issuer: "https://id.example.com", JWKSURL: "https://id.example.com/jwks", Resource: "https://mcp.example.com/mcp"}
	if !c.MCP.OAuth.Enabled() || c.MCP.OAuth != want {
		t.Fatalf("MCP.OAuth = %+v, want %+v（开启）", c.MCP.OAuth, want)
	}
}

// 配了就要三项都配且格式合法；MCP 入口没开却配了也启动失败。错误里指出变量名
func TestLoad_MCPOAuthInvalid(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		key  string
	}{
		{"只配签发方", map[string]string{"MASTER_MCP_OAUTH_JWKS_URL": "", "MASTER_MCP_OAUTH_RESOURCE": ""}, "MASTER_MCP_OAUTH_JWKS_URL"},
		{"缺资源地址", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": ""}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址结尾斜杠", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/mcp/"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址只有主机加斜杠", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址带查询", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/mcp?x=1"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址带片段", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/mcp#a"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址路径里有特殊字符", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "https://mcp.example.com/m%20cp"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"资源地址是 http", map[string]string{"MASTER_MCP_OAUTH_RESOURCE": "http://mcp.example.com/mcp"}, "MASTER_MCP_OAUTH_RESOURCE"},
		{"签发方是 http", map[string]string{"MASTER_MCP_OAUTH_ISSUER": "http://id.example.com"}, "MASTER_MCP_OAUTH_ISSUER"},
		{"签发方带查询", map[string]string{"MASTER_MCP_OAUTH_ISSUER": "https://id.example.com?x=1"}, "MASTER_MCP_OAUTH_ISSUER"},
		{"签发方没有主机", map[string]string{"MASTER_MCP_OAUTH_ISSUER": "https:///path"}, "MASTER_MCP_OAUTH_ISSUER"},
		{"签发方带用户名", map[string]string{"MASTER_MCP_OAUTH_ISSUER": "https://user@id.example.com"}, "MASTER_MCP_OAUTH_ISSUER"},
		{"公钥地址是 http", map[string]string{"MASTER_MCP_OAUTH_JWKS_URL": "http://id.example.com/jwks"}, "MASTER_MCP_OAUTH_JWKS_URL"},
		{"公钥地址不是网址", map[string]string{"MASTER_MCP_OAUTH_JWKS_URL": "id.example.com/jwks"}, "MASTER_MCP_OAUTH_JWKS_URL"},
		{"MCP 入口没开", map[string]string{"MASTER_MCP_PORT": "0"}, "MASTER_MCP_PORT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearEnv(t)
			setRequired(t)
			for k, v := range testMCPOAuth {
				t.Setenv(k, v)
			}
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), c.key) {
				t.Fatalf("应失败并指出 %s，实际 %v", c.key, err)
			}
		})
	}
	// 阳性对照：同一组变量不改时能启动
	clearEnv(t)
	setRequired(t)
	for k, v := range testMCPOAuth {
		t.Setenv(k, v)
	}
	mustLoad(t)
}

// 测试工具名单：不配 = 空（与没有这项时一样）；配了按逗号分隔取到；格式不对启动失败并指出变量名
func TestLoad_TestTools(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	if c := mustLoad(t); !c.TestTools.List().IsEmpty() {
		t.Fatalf("不配时应为空：%+v", c.TestTools)
	}
	t.Setenv("MASTER_TESTTOOL_NAMESPACES", "example-testing, example-tools")
	t.Setenv("MASTER_TESTTOOL_EVENT_API_PREFIXES", "testing.example.com/")
	t.Setenv("MASTER_TESTTOOL_ANNOTATION_PREFIXES", "testing.example.com/, example-injector-")
	l := mustLoad(t).TestTools.List()
	if !l.HasNamespace("example-tools") || !l.HasEventSource("testing.example.com/v1") || l.HasNamespace("shop") {
		t.Fatalf("名单没取对：%+v", l)
	}
	if !l.HasAnnotation("testing.example.com/exp-normal-image") || !l.HasAnnotation("example-injector-x") || l.HasAnnotation("example.com/keep") {
		t.Fatalf("注解前缀没取对：%+v", l)
	}
	for key, bad := range map[string]string{
		"MASTER_TESTTOOL_NAMESPACES":          "example-testing,,x",
		"MASTER_TESTTOOL_EVENT_API_PREFIXES":  "testing.example.com",
		"MASTER_TESTTOOL_ANNOTATION_PREFIXES": "Testing.example.com/",
	} {
		t.Run(key, func(t *testing.T) {
			clearEnv(t)
			setRequired(t)
			t.Setenv(key, bad)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s=%q 应启动失败并指出变量名：%v", key, bad, err)
			}
		})
	}
}

// 身份键没填就是 issuer，末尾有没有斜杠都原样：已有的外部身份是按原样存的，动了以前的账号就认不出来
func TestOIDCConfig_IdentityIssuerIsVerbatim(t *testing.T) {
	for _, c := range []struct {
		config OIDCConfig
		want   string
	}{
		{OIDCConfig{Issuer: "https://id.example.com"}, "https://id.example.com"},
		{OIDCConfig{Issuer: "https://id.example.com/"}, "https://id.example.com/"},
		{OIDCConfig{Issuer: "https://new.example.com", IdentityKey: "https://old.example.com/"}, "https://old.example.com/"},
	} {
		if got := c.config.IdentityIssuer(); got != c.want {
			t.Errorf("%+v → %q", c.config, got)
		}
	}
}
