// Package owncredtest 核对配置结构体里的凭据变量都列进了 owncred 的名单（主控与 Station 两边配置的测试用）。
package owncredtest

import (
	"reflect"
	"regexp"
	"slices"
	"strings"

	"AtlHyper/model_v3/owncred"
)

// credentialLike 名字像凭据的变量
var credentialLike = regexp.MustCompile(`SECRET|PASSWORD|TOKEN|KEY|CREDENTIAL|_AUTH$|DSN`)

// notCredentials 名字像、但值不是凭据的
var notCredentials = []string{
	"GITHUB_PRIVATE_KEY_PATH",   // 文件在哪；文件本身在挂进来的 Secret 里，按卷认
	"MASTER_MCP_OAUTH_JWKS_URL", // 公钥集的地址
	"MASTER_OIDC_IDENTITY_KEY",  // 外部身份的签发方（一个公开的网址）
}

// UnlistedIn 一个配置结构体（字段标签 env:"…"）里名字像凭据、却没列进名单的变量
func UnlistedIn(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("env"), ",")
		if name == "" {
			if f.Type.Kind() == reflect.Struct {
				out = append(out, UnlistedIn(f.Type)...)
			}
			continue
		}
		if credentialLike.MatchString(name) && !owncred.IsVariable(name) && !slices.Contains(notCredentials, name) {
			out = append(out, name)
		}
	}
	return out
}
