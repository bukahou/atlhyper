// Package mcpserver MCP 入口：把 AI 工具注册表里对外开放的工具，经 MCP（Streamable HTTP，无状态）
// 提供给外部的 AI 客户端。
//
// 入口与网页在同一个端口上（挂在哪、按地址限次见 api/gateway/program_door.go）。每个请求都要带访问令牌：服务账号的访问令牌，
// 或本系统签给某个程序的访问令牌（成员在允许页上点过允许，见 auth/programaccess）——后者按成员现在的等级。
// 工具清单按调用者当前的角色等级过滤；调用经 AI 工具底座（investigate/ai/toolbase：再查一遍权限、带下发者、
// 每次调用记审计），入口自己判定的失败（参数不是对象、集群不对）也按同一个审计构造函数记。
package mcpserver

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/auth/apitoken"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/agent"
)

// TokenAuthenticator 校验访问令牌（由 auth/apitoken.Authenticator 满足）。
// 令牌无效时返回能用 errors.Is 认出 apitoken.ErrInvalidToken 的错误；其他错误表示暂时无法校验（回 5xx，不当成无效）
type TokenAuthenticator interface {
	Authenticate(ctx context.Context, plaintext string) (apitoken.Caller, error)
}

var _ TokenAuthenticator = (*apitoken.Authenticator)(nil)

// MemberPrograms 成员连着的外部程序（auth/programaccess.ProgramAccess 满足）
type MemberPrograms interface {
	// Protect 核对过令牌与账号才交给 next；没过的由它回答（带着去哪里授权的质询）
	Protect(next http.Handler, maxBodyBytes int64) http.Handler
	// CallerFrom 经 Protect 进来的这次调用是谁，等级是现在的
	CallerFrom(ctx context.Context) (*programaccess.Caller, error)
}

var _ MemberPrograms = (*programaccess.ProgramAccess)(nil)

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
	Version string // 报给客户端的服务端版本；不填时取构建信息

	// Tools 工具注册表（列每一级的清单用）；Base 是调工具的唯一门
	Tools         *toolkit.Registry
	Base          toolbase.Base
	Authenticator TokenAuthenticator // 服务账号的访问令牌
	Programs      MemberPrograms     // 成员授权过的外部程序的访问令牌
	Clusters      ClusterLister
	Audit         AuditRecorder
	// ClientIPHeader 审计里记来源地址时信任的头名，见 shared/clientip
	ClientIPHeader string
	// Allowed 某一级是否拥有某项权限（网关的权限表）
	Allowed func(level int, permission string) bool
	// Levels 全部角色等级：启动时为每一级备好它看得到的工具清单
	Levels []int

	RateLimitPerMinute int           // 每个调用者（一枚服务账号令牌 / 一个成员）每分钟的请求数；0 用默认值
	MaxResultRunes     int           // 单次工具结果的字符上限；0 用默认值
	MaxBodyBytes       int64         // 请求体上限；0 用默认值
	CallTimeout        time.Duration // 单次工具调用的时限；0 用默认值
}
