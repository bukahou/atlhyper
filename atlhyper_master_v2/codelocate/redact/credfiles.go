package redact

import (
	"path"
	"strings"
)

// credentialFilePatterns 公认按设计就装凭据的文件名（只认文件名，不看目录；不分大小写）。名单只在这里一份：
// 页面的片段与提交改动不给这类文件的内容；AI 的读文件按它把这类文件定为凭据档（整份不交给 AI），工具说明也从它渲染。
// 这是禁止名单：仓库里的文件类型穷举不完，对代码与清单不另设允许名单
var credentialFilePatterns = []string{
	".env", ".env.*", "*.env", "*.pem", "*.key", "*.p12", "*.pfx", "*.tfvars", "*.tfstate",
	"id_rsa", "id_ed25519", "*.kubeconfig", "credentials.json",
}

// CredentialFilePatterns 名单（给说明渲染用）
func CredentialFilePatterns() []string { return append([]string(nil), credentialFilePatterns...) }

// IsCredentialFile 仓库里的这个路径是不是公认的凭据类文件（按文件名）
func IsCredentialFile(repoPath string) bool {
	name := strings.ToLower(path.Base(strings.TrimSpace(repoPath)))
	if name == "" || name == "." || name == "/" {
		return false
	}
	for _, p := range credentialFilePatterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}
