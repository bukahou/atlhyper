package atlhyper_master_v2

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/auth/oauthtoken"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/mcpserver"
)

// newMCPOAuth MCP 入口当 OAuth 资源服务器的配置（只在 cfg.MCP.OAuth.Enabled() 时调）：
// 校验器按配置的签发方、公钥集与资源地址核对令牌，要求的范围取 MCP 入口的那一个
func newMCPOAuth(cfg *config.AppConfig, accounts oauthtoken.Accounts) (*mcpserver.OAuthConfig, error) {
	o := cfg.MCP.OAuth
	verifier, err := oauthtoken.NewAuthenticator(oauthtoken.Config{
		Issuer: o.Issuer, JWKSURL: o.JWKSURL, Resource: o.Resource, RequiredScope: mcpserver.ScopeRead,
	}, accounts)
	if err != nil {
		return nil, fmt.Errorf("初始化授权服务器签的令牌的校验: %w", err)
	}
	// 成员按「签发方 + sub」认：外部身份是网页登录时按外部登录的签发方落库的，两边字面不同就一个也认不出
	switch {
	case !cfg.OIDC.Enabled():
		log.Warn("MCP 的 OAuth 已开，但网页没开外部登录：只认得出以前用同一签发方登录过的成员", "mcpIssuer", o.Issuer)
	case cfg.OIDC.IdentityIssuer() != o.Issuer:
		log.Warn("MCP 的 OAuth 签发方与网页登录的签发方字面不同：按令牌认不出网页登录建的成员",
			"mcpIssuer", o.Issuer, "externalLoginIssuer", cfg.OIDC.IdentityIssuer())
	}
	return &mcpserver.OAuthConfig{Resource: o.Resource, AuthorizationServer: o.Issuer, Authenticator: verifier}, nil
}
