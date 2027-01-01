// ai_provider_input.go 核对填进来的服务地址，规整填进来的密钥。

package admin

import (
	"fmt"
	"net/url"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
)

// baseURLProblem 接口地址哪里不合格；空串（用默认地址）与合格的返回空串
func baseURLProblem(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return model.ProblemFormat
	case u.User != nil:
		return model.ProblemHasCredentials // 地址会给能看设置的人看
	}
	return ""
}

// normalizeAPIKey 清理粘贴带入的杂质（用户 2026-10-12 批准 B2）
//   - 所有 provider：去首尾空白 / 换行
//   - bedrock：去掉误带的 "Bearer " 前缀（请求头由 SDK 生成）与中间夹带的空白；
//     字符集外的字符拒绝（⛔ 不做 Base64 试解码：长 / 短期 key 的格式未完整公开，试解码有误拒风险）；
//     含引号直接拒绝 ——
//     引号多来自 `terraform output` 未加 -raw，替用户删掉有误删真实字符的风险
//
// 曾因此类杂质得到难以排查的 403「Invalid API Key format: Base64 decoding failed」。
func normalizeAPIKey(provider, raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if provider != "bedrock" {
		return key, nil
	}
	if len(key) >= 7 && strings.EqualFold(key[:7], "bearer ") {
		key = strings.TrimSpace(key[7:])
	}
	if strings.ContainsAny(key, `"'`) {
		return "", fmt.Errorf("API key 含引号：请粘贴不带引号的纯 key（如用 terraform output -raw）")
	}
	// key 不含空白：终端折行复制会在中间带进换行 / 空格，一并去掉
	key = strings.Join(strings.Fields(key), "")
	// 只允许 base64 / base64url 与短期 key 前缀用到的字符；其余（全角符号、省略号等）多为复制残缺
	for _, r := range key {
		if !isBedrockKeyRune(r) {
			return "", fmt.Errorf("API key 含非法字符 %q：请重新完整复制 key", r)
		}
	}
	return key, nil
}

func isBedrockKeyRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') ||
		r == '+' || r == '/' || r == '=' || r == '-' || r == '_'
}
