// Package mcpserver MCP 入口：把 AI 工具注册表里对外开放的工具，经 MCP（Streamable HTTP，无状态）
// 提供给外部的 AI 客户端。
//
// 入口有自己的监听端口，与 Web API（gateway）、Agent 入口（agentsdk）并列。
// 每个请求都要带访问令牌：服务账号的访问令牌，或（配了 OAuth 时）外部授权服务器签给本入口的访问令牌——
// 后者按令牌里的人认出成员，入口同时提供资源元数据（RFC 9728），没带令牌时在 401 里指路。
// 工具清单按调用者当前的角色等级过滤；调用经 AI 工具底座（ai/toolbase：再查一遍权限、带下发者、
// 每次调用记审计），入口自己判定的失败（参数不是对象、集群不对）也按同一个审计构造函数记。
package mcpserver

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/auth/oauthtoken"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/agent"
)

// TokenAuthenticator 校验访问令牌（由 auth/apitoken.Authenticator 满足）。
// 令牌无效时返回能用 errors.Is 认出 apitoken.ErrInvalidToken 的错误；其他错误表示暂时无法校验（回 5xx，不当成无效）
type TokenAuthenticator interface {
	Authenticate(ctx context.Context, plaintext string) (apitoken.Caller, error)
}

var _ TokenAuthenticator = (*apitoken.Authenticator)(nil)

// MemberAuthenticator 校验外部授权服务器签给本入口的访问令牌并认出成员（由 auth/oauthtoken.Authenticator 满足）。
// 令牌无效 / 范围不够 / 没有可用的成员分别返回能用 errors.Is 认出 oauthtoken.ErrInvalidToken / ErrInsufficientScope / ErrNoMember 的错误；
// 其他错误表示暂时无法校验（回 5xx）
type MemberAuthenticator interface {
	Authenticate(ctx context.Context, token string) (oauthtoken.Caller, error)
}

var _ MemberAuthenticator = (*oauthtoken.Authenticator)(nil)

// OAuthConfig 入口当 OAuth 资源服务器：提供资源元数据（RFC 9728），并认外部授权服务器签的访问令牌
type OAuthConfig struct {
	// Resource 本入口的资源地址（客户端连的 MCP 地址，逐字）：资源元数据的 resource；元数据的地址由它拼出
	Resource string
	// AuthorizationServer 授权服务器的签发方地址（资源元数据的 authorization_servers）
	AuthorizationServer string
	Authenticator       MemberAuthenticator
}

// ClusterLister 正在上报的集群
type ClusterLister interface {
	ListClusters(ctx context.Context) ([]agent.ClusterInfo, error)
}

// AuditRecorder 写一条审计
type AuditRecorder interface {
	Create(ctx context.Context, entry *database.AuditLog) error
}

// Config MCP 入口的配置与依赖
type Config struct {
	Port    int
	Version string // 报给客户端的服务端版本；不填时取构建信息

	// Tools 工具注册表（列每一级的清单用）；Base 是调工具的唯一门
	Tools         *toolkit.Registry
	Base          toolbase.Base
	Authenticator TokenAuthenticator // 服务账号的访问令牌
	// OAuth 认外部授权服务器签的访问令牌（可选）；nil = 只认服务账号令牌，也不提供资源元数据
	OAuth    *OAuthConfig
	Clusters ClusterLister
	Audit    AuditRecorder
	// Allowed 某一级是否拥有某项权限（网关的权限表）
	Allowed func(level int, permission string) bool
	// Levels 全部角色等级：启动时为每一级备好它看得到的工具清单
	Levels []int

	RateLimitPerMinute int           // 每个调用者（一枚服务账号令牌 / 一个成员）每分钟的请求数；0 用默认值
	MaxResultRunes     int           // 单次工具结果的字符上限；0 用默认值
	MaxBodyBytes       int64         // 请求体上限；0 用默认值
	CallTimeout        time.Duration // 单次工具调用的时限；0 用默认值
}
