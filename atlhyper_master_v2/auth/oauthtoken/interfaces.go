// Package oauthtoken 外部授权服务器签给本入口的访问令牌（OAuth 2.0 的 JWT 访问令牌，RFC 9068）。
//
// 校验：头部 typ 是 at+jwt、只认 RS256、带 kid；公钥取自签发方的公钥集（JWKS，缓存不超过 1 小时，遇到不认识的 kid 限频重取）；
// iss 逐字等于配置的签发方、aud 只有一个且逐字等于本入口的资源地址、exp / iat 在（留了钟差的）时效内、scope 含要求的范围。
// 校验通过后按令牌里的人（iss + sub）找本系统的外部身份 → 成员；每次都从库里读成员，停用、改等级立即生效。
// ⛔ 令牌原文不进错误信息与日志；⛔ 收到的令牌不转给任何别的服务。
package oauthtoken

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

var (
	// ErrInvalidToken 令牌无效：格式、签名、typ、签发方、受众、时效、必填字段任一不对，或签它的公钥不在签发方的公钥集里
	ErrInvalidToken = errors.New("访问令牌无效")
	// ErrInsufficientScope 令牌有效，但不带要求的范围
	ErrInsufficientScope = errors.New("访问令牌的范围不够")
	// ErrNoMember 令牌有效，但这个人在本系统里没有可用的成员账号：没有对应的外部身份、账号不存在、不是人的账号、已停用
	ErrNoMember = errors.New("没有可用的成员账号")
)

// 以上三种之外的错误 = 暂时无法校验（取不到公钥、查库失败）：调用方回 5xx，⛔ 不当成令牌无效。
// 返回的错误都包着原因（只供日志），调用方用 errors.Is 判断，⛔ 不看文字。

// ClockSkew 核对 exp / iat / nbf 时容许的钟差
const ClockSkew = 30 * time.Second

// Accounts 认出成员用到的账号读取（由 service.Service 满足）
type Accounts interface {
	FindUserIDByIdentity(ctx context.Context, issuer, subject string) (int64, bool, error)
	GetUserByID(ctx context.Context, id int64) (*database.User, error) // 不存在返回 (nil, nil)
}

// Config 校验的配置
type Config struct {
	Issuer        string // 签发方：令牌的 iss 逐字等于它；也按它查外部身份
	JWKSURL       string // 签发方的公钥集地址
	Resource      string // 本入口的资源地址：令牌的 aud 逐字等于它
	RequiredScope string // 令牌必须带的范围

	HTTPClient *http.Client     // 取公钥集用；nil = 带超时的默认客户端
	Now        func() time.Time // nil = time.Now
}

// Caller 令牌校验通过、认出的成员
type Caller struct {
	UserID    int64
	Name      string // 怎么称呼这个人（database.User.Label）
	Level     int    // 成员当前的角色等级（每次从库里读）
	ClientID  string
	Scopes    []string
	ExpiresAt time.Time
}
