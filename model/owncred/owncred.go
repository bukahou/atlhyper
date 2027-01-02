// Package owncred AtlHyper 自己的凭据：主控与 Station 从哪些环境变量读它们。
//
// 名字是程序认的变量名，不随安装方式变（装在哪个命名空间、Secret 叫什么都可以改），所以「哪个 Pod 是 AtlHyper 自己的」
// 「哪个 Secret、ConfigMap 里放着它的凭据」都从这一份名单认（见 cluster.OwnSecrets）。
// 新增一项凭据配置时加在这里；两边的配置结构体有没有漏由各自的测试核对。
package owncred

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// variables 主控与 Station 自己的凭据变量
var variables = []string{
	// 主控
	"MASTER_JWT_SECRET",
	"MASTER_ENCRYPTION_KEY",
	"MASTER_ENCRYPTION_PREVIOUS_KEYS",
	"MASTER_ADMIN_PASSWORD",
	"MASTER_DB_DSN", // 连接地址里带着密码
	"MASTER_BOOTSTRAP_AGENT_TOKEN",
	"MASTER_OIDC_CLIENT_SECRET",
	"MASTER_OIDC_COOKIE_SECRET",
	"MASTER_AI_SEED_API_KEY",
	"MASTER_SMTP_USERNAME", // 有的邮件服务拿访问密钥的编号当用户名
	"MASTER_SMTP_PASSWORD",
	// Station
	"AGENT_MASTER_TOKEN",
}

// addressVariables 自己的地址变量：平时不是凭据，地址里直接写了密码时才是
var addressVariables = []string{"AGENT_CLICKHOUSE_ENDPOINT"}

// podOnlyVariables 名字很常见、别的应用也会用的：只有写在自己的 Pod 上时才算（见 IsValueInOwnPod）
var podOnlyVariables = []string{"CLICKHOUSE_PASSWORD", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}

// programVariables 不是凭据、但只有 AtlHyper 自己的程序才读的必填变量：每台节点上的 Agent 不带凭据，靠它认
var programVariables = []string{"AGENT_STATION_URL"}

// IsProgramVariable 从环境变量读这个名字的是不是 AtlHyper 自己的程序（主控、Station、每台节点上的 Agent）
func IsProgramVariable(name string) bool {
	return IsVariable(name) || slices.Contains(programVariables, name)
}

// Variables 名字固定的那些凭据变量（测试与说明用）；每一家外部登录的客户端密钥另见 providerSecret
func Variables() []string { return slices.Clone(variables) }

// providerSecret 开几家外部登录时，每一家的客户端密钥：名字里带着上游名，列不全，按样子认
var providerSecret = regexp.MustCompile(`^MASTER_OIDC_[A-Z0-9_]+_CLIENT_SECRET$`)

// IsVariable 这个变量名放的是不是 AtlHyper 自己的凭据
func IsVariable(name string) bool {
	return slices.Contains(variables, name) || providerSecret.MatchString(name)
}

// IsValue 名字与值合起来是不是 AtlHyper 自己的凭据：凭据变量写了值的；自己的地址变量里直接写了密码的
// （写成 $(变量) 的由 K8s 换掉，不是密码本身）
func IsValue(name, value string) bool {
	if value == "" {
		return false
	}
	return IsVariable(name) || slices.Contains(addressVariables, name) && hasInlinePassword(value)
}

// IsValueInOwnPod 同 IsValue，用在已经认出是 AtlHyper 自己的 Pod（与工作负载）上：名字常见的那几个也算
func IsValueInOwnPod(name, value string) bool {
	return IsValue(name, value) || value != "" && slices.Contains(podOnlyVariables, name)
}

func hasInlinePassword(address string) bool {
	_, rest, ok := strings.Cut(address, "://")
	if !ok {
		return false
	}
	authority, _, _ := strings.Cut(rest, "/")
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return urlQueryHasPassword(address)
	}
	_, password, has := strings.Cut(authority[:at], ":")
	return has && password != "" && !isReference(password)
}

// urlQueryHasPassword 密码写在网址参数里的（ClickHouse 的地址两种写法都认）
func urlQueryHasPassword(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return true // 读不懂的地址按带着密码算
	}
	p := u.Query().Get("password")
	return p != "" && !isReference(p)
}

func isReference(v string) bool { return strings.HasPrefix(v, "$(") && strings.HasSuffix(v, ")") }
