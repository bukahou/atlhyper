package oauthtoken

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// Authenticator 校验外部授权服务器签的访问令牌，并认出本系统的成员（对外唯一入口）
type Authenticator struct {
	issuer   string
	verifier *verifier
	accounts Accounts
}

// NewAuthenticator 创建 Authenticator；不连签发方（第一次校验时才取公钥集，签发方暂时不可达不阻塞启动）
func NewAuthenticator(cfg Config, accounts Accounts) (*Authenticator, error) {
	switch {
	case cfg.Issuer == "":
		return nil, errors.New("oauthtoken: 缺签发方")
	case cfg.JWKSURL == "":
		return nil, errors.New("oauthtoken: 缺公钥集地址")
	case cfg.Resource == "":
		return nil, errors.New("oauthtoken: 缺资源地址")
	case cfg.RequiredScope == "":
		return nil, errors.New("oauthtoken: 缺要求的范围")
	case accounts == nil:
		return nil, errors.New("oauthtoken: 缺账号读取")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: fetchTimeout}
	}
	keys := newKeySet(cfg.JWKSURL, cfg.HTTPClient, cfg.Now)
	return &Authenticator{issuer: cfg.Issuer, verifier: newVerifier(cfg, keys), accounts: accounts}, nil
}

// Authenticate 校验令牌原文，返回成员。
// 令牌无效 → ErrInvalidToken；范围不够 → ErrInsufficientScope；认不出可用的成员 → ErrNoMember；
// 取不到公钥、查库失败 → 其他错误（暂时无法校验）。⛔ 令牌原文不进错误信息
func (a *Authenticator) Authenticate(ctx context.Context, raw string) (Caller, error) {
	token, err := a.verifier.verify(ctx, raw)
	if err != nil {
		return Caller{}, err
	}
	// 令牌的 iss 已逐字核对等于配置的签发方：外部身份按配置的签发方查（与网页登录落库时同一个值）
	userID, found, err := a.accounts.FindUserIDByIdentity(ctx, a.issuer, token.Subject)
	if err != nil {
		return Caller{}, fmt.Errorf("查询外部身份: %w", err)
	}
	if !found {
		return Caller{}, fmt.Errorf("%w：没有对应的外部身份", ErrNoMember)
	}
	user, err := a.accounts.GetUserByID(ctx, userID)
	if err != nil {
		return Caller{}, fmt.Errorf("查询成员: %w", err)
	}
	switch {
	case user == nil:
		return Caller{}, fmt.Errorf("%w：外部身份指向的账号 %d 不存在", ErrNoMember, userID)
	case user.IsServiceAccount():
		return Caller{}, fmt.Errorf("%w：外部身份指向的是服务账号 %d", ErrNoMember, userID)
	case user.Status != database.UserStatusActive:
		return Caller{}, fmt.Errorf("%w：成员 %d 已停用", ErrNoMember, userID)
	}
	return Caller{
		UserID:    user.ID,
		Username:  user.Username,
		Level:     user.Role,
		ClientID:  token.ClientID,
		Scopes:    token.Scopes,
		ExpiresAt: token.ExpiresAt,
	}, nil
}
