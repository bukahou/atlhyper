// audit_sanitize.go 请求体写进审计之前去掉凭据。

package middleware

import (
	"encoding/json"
	"strings"
)

// sensitiveKeyParts 键名（小写、去掉 _ 与 -）含这些片段即视为凭据
var sensitiveKeyParts = []string{
	"password", "passwd", "secret", "token", "apikey", "accesskey", "privatekey",
	"credential", "authorization", "cookie", "webhook",
	"manifest", // 应用清单里可能有 Secret 的明文
}

const (
	redactedMark    = "***"
	maxAuditBodyLen = 500
)

// sanitizeRequestBody 脱敏请求体后写入审计：按 JSON 解析，任意层级的凭据类键，其字符串值
// （或整个对象 / 数组）替换为 ***；数字与布尔不是凭据，原样保留（token 用量、上限等）。
// 不是 JSON 的请求体不记录内容（失败即关）。
func sanitizeRequestBody(body string) string {
	if len(body) == 0 {
		return ""
	}
	var parsed interface{}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return "[非 JSON 请求体，未记录内容]"
	}
	out, err := json.Marshal(redactCredentials(parsed))
	if err != nil {
		return "[请求体无法记录]"
	}
	if runes := []rune(string(out)); len(runes) > maxAuditBodyLen {
		return string(runes[:maxAuditBodyLen]) + "..."
	}
	return string(out)
}

// redactCredentials 递归替换凭据类键的值
func redactCredentials(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, val := range t {
			if isCredentialKey(k) {
				switch val.(type) {
				case string, map[string]interface{}, []interface{}:
					t[k] = redactedMark
					continue
				}
			}
			t[k] = redactCredentials(val)
		}
	case []interface{}:
		for i := range t {
			t[i] = redactCredentials(t[i])
		}
	}
	return v
}

func isCredentialKey(key string) bool {
	k := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
	for _, part := range sensitiveKeyParts {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}
