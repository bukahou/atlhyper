package tools

import (
	"strings"

	"AtlHyper/atlhyper_master/code/codelocate/redact"
)

// credentialFileParam 用法表的细分：参数 param 是凭据类文件的路径（名单在 redact）
func credentialFileParam(param string) func(map[string]any) bool {
	return func(fields map[string]any) bool {
		p, _ := fields[param].(string)
		return redact.IsCredentialFile(p)
	}
}

// insteadOfCredentialFile 凭据类文件被拦下时交给模型的话（名单从 redact 渲染）
func insteadOfCredentialFile() string {
	return "按文件名认（" + strings.Join(redact.CredentialFilePatterns(), "、") + "），整份不给；要知道用到哪些配置项，看读取它们的代码。"
}
