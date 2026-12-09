package config

import (
	"fmt"
	"net/url"
	"strings"
)

// validateOAuth MCP 入口当资源服务器的三项：都不配 = 关闭；配了就三项都要配、都是 https 地址，且 MCP 入口要开着。
// 资源地址逐字用作令牌的受众与资源元数据的 resource，所以不带查询、片段与结尾斜杠，路径只用不必转义的字符
// （元数据地址由它拼出：/.well-known/oauth-protected-resource + 路径）
func (c MCPConfig) validateOAuth() []error {
	o := c.OAuth
	if !o.Enabled() {
		return nil
	}
	var errs []error
	if c.Port <= 0 {
		errs = append(errs, fmt.Errorf("MASTER_MCP_PORT: 配了 MASTER_MCP_OAUTH_* 时 MCP 入口必须开着（端口大于 0）"))
	}
	fields := []struct {
		key, value string
		check      func(*url.URL) error
	}{
		{"MASTER_MCP_OAUTH_ISSUER", o.Issuer, checkIssuerURL},
		{"MASTER_MCP_OAUTH_JWKS_URL", o.JWKSURL, func(*url.URL) error { return nil }},
		{"MASTER_MCP_OAUTH_RESOURCE", o.Resource, checkResourceURL},
	}
	for _, f := range fields {
		if f.value == "" {
			errs = append(errs, fmt.Errorf("%s: 开启 MCP 的 OAuth（设置了 MASTER_MCP_OAUTH_* 任一项）时必填", f.key))
			continue
		}
		u, err := parseHTTPSURL(f.value)
		if err == nil {
			err = f.check(u)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.key, err))
		}
	}
	return errs
}

// parseHTTPSURL 绝对的 https 地址：有主机、不带用户名、不带片段
func parseHTTPSURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return nil, fmt.Errorf("不是合法的网址: %w", err)
	case u.Scheme != "https":
		return nil, fmt.Errorf("须是 https 地址，实际 %q", raw)
	case u.Host == "":
		return nil, fmt.Errorf("缺主机名，实际 %q", raw)
	case u.User != nil:
		return nil, fmt.Errorf("不能带用户名")
	case strings.Contains(raw, "#"):
		return nil, fmt.Errorf("不能带片段（#）")
	}
	return u, nil
}

// checkIssuerURL 签发方不带查询（RFC 8414 §2）
func checkIssuerURL(u *url.URL) error {
	if strings.Contains(u.String(), "?") {
		return fmt.Errorf("不能带查询（?）")
	}
	return nil
}

// checkResourceURL 资源地址：不带查询、不以斜杠结尾，路径只由字母、数字与 - . _ ~ / 组成
func checkResourceURL(u *url.URL) error {
	switch {
	case strings.Contains(u.String(), "?"):
		return fmt.Errorf("不能带查询（?）")
	case strings.HasSuffix(u.EscapedPath(), "/"):
		return fmt.Errorf("不能以斜杠结尾（令牌的受众逐字比对，带不带斜杠是两个地址）")
	}
	for _, r := range u.EscapedPath() {
		if !isResourcePathChar(r) {
			return fmt.Errorf("路径里有须转义的字符 %q（只用字母、数字与 - . _ ~ /）", r)
		}
	}
	return nil
}

func isResourcePathChar(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("-._~/", r)
}
