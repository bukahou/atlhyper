package mcpserver

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	// wellKnownResourceMetadata 资源元数据的 well-known 前缀（RFC 9728 §3）
	wellKnownResourceMetadata = "/.well-known/oauth-protected-resource"
	// resourceName 资源元数据里给人看的名字
	resourceName = "AtlHyper"
	// bearerMethodHeader 令牌只认放在 Authorization 头里（MCP 规范禁止放在查询串里）
	bearerMethodHeader = "header"

	// RFC 6750 §3.1 的错误码
	challengeInvalidToken      = "invalid_token"
	challengeInsufficientScope = "insufficient_scope"
)

// resourceServer 入口当 OAuth 资源服务器的那一部分：资源元数据与 401 / 403 里的质询
type resourceServer struct {
	authenticator MemberAuthenticator
	// metadataURL 资源元数据的地址（写进 WWW-Authenticate 的 resource_metadata）
	metadataURL string
	// metadataPaths 本入口上提供资源元数据的路径：带资源路径的规范位置（RFC 9728 §3.1），以及根路径
	// （MCP 规范：响应里没有 resource_metadata 时，客户端先试前者、再试后者）
	metadataPaths []string
	metadata      http.Handler
}

func newResourceServer(cfg *OAuthConfig) (*resourceServer, error) {
	switch {
	case cfg.Authenticator == nil:
		return nil, errors.New("缺授权服务器签的令牌的校验器")
	case cfg.AuthorizationServer == "":
		return nil, errors.New("缺授权服务器")
	}
	resource, err := url.Parse(cfg.Resource)
	if err != nil || resource.Scheme == "" || resource.Host == "" {
		return nil, fmt.Errorf("资源地址不是绝对地址: %q", cfg.Resource)
	}
	// 元数据地址 = 资源地址的主机 + well-known 前缀 + 资源地址的路径
	metadataURL := url.URL{Scheme: resource.Scheme, Host: resource.Host, Path: wellKnownResourceMetadata + resource.Path}
	paths := []string{wellKnownResourceMetadata + resource.Path}
	if resource.Path != "" {
		paths = append(paths, wellKnownResourceMetadata)
	}
	return &resourceServer{
		authenticator: cfg.Authenticator,
		metadataURL:   metadataURL.String(),
		metadataPaths: paths,
		metadata: auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			// 逐字用配置的值（不用解析后重新拼的）：客户端与授权服务器都按字面比对
			Resource:               cfg.Resource,
			AuthorizationServers:   []string{cfg.AuthorizationServer},
			ScopesSupported:        []string{ScopeRead},
			BearerMethodsSupported: []string{bearerMethodHeader},
			ResourceName:           resourceName,
		}),
	}, nil
}

// ServeHTTP 资源元数据（公开、可跨源读取）；well-known 下别的路径 404
func (rs *resourceServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !slices.Contains(rs.metadataPaths, r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	rs.metadata.ServeHTTP(w, r)
}

// challenge WWW-Authenticate 的值：Bearer 质询（RFC 6750 §3），带资源元数据的地址（RFC 9728 §5.1）与要求的范围；
// errorCode 为空时不带 error（没带令牌时规范要求不带）
func (rs *resourceServer) challenge(errorCode string) string {
	var params []authParam
	if errorCode != "" {
		params = append(params, authParam{"error", errorCode})
	}
	params = append(params, authParam{"resource_metadata", rs.metadataURL}, authParam{"scope", ScopeRead})
	return formatChallenge("Bearer", params)
}

// authParam 质询里的一个参数
type authParam struct{ name, value string }

// formatChallenge 拼一条质询：scheme 后跟 name="value"，以逗号分隔；值按 RFC 9110 §5.6.4 的带引号字符串转义
func formatChallenge(scheme string, params []authParam) string {
	var b strings.Builder
	b.WriteString(scheme)
	for i, p := range params {
		if i == 0 {
			b.WriteByte(' ')
		} else {
			b.WriteString(", ")
		}
		b.WriteString(p.name)
		b.WriteString(`="`)
		for _, r := range p.value {
			if r == '"' || r == '\\' {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
	}
	return b.String()
}
