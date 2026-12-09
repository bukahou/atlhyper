package tools

import (
	"path"
	"strings"
)

// credentialFilePatterns 公认按设计就装凭据的文件名（只认文件名，不看目录；不分大小写）。名单只在这里一份：
// github_read_file 的用法表按它把这类文件定为凭据档（整份不交给 AI），工具说明也从它渲染。
// 这是禁止名单：仓库里的文件类型穷举不完，对代码与清单不另设允许名单
var credentialFilePatterns = []string{
	".env", ".env.*", "*.env", "*.pem", "*.key", "*.p12", "*.pfx", "*.tfvars", "*.tfstate",
	"id_rsa", "id_ed25519", "*.kubeconfig", "credentials.json",
}

// isCredentialFile 仓库里的这个路径是不是公认的凭据类文件（按文件名）
func isCredentialFile(repoPath string) bool {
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

// credentialFileParam 用法表的细分：参数 param 是凭据类文件的路径
func credentialFileParam(param string) func(map[string]any) bool {
	return func(fields map[string]any) bool {
		p, _ := fields[param].(string)
		return isCredentialFile(p)
	}
}

// insteadOfCredentialFile 凭据类文件被拦下时交给模型的话（名单从 credentialFilePatterns 渲染）
func insteadOfCredentialFile() string {
	return "按文件名认（" + strings.Join(credentialFilePatterns, "、") + "），整份不给；要知道用到哪些配置项，看读取它们的代码。"
}
