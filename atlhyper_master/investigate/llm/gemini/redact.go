package gemini

import (
	"net/url"
	"strings"
)

// redactedError 错误文字里的 API Key 已抹掉；Unwrap 保留原错误链，只供 errors.Is / As 分类。
// ⛔ 不要打印 Unwrap 出来的原错误：里面仍带着密钥
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactAPIKey 抹掉错误文字里的 API Key，往上交、写日志之前都要先过一遍：SDK 把它放在请求头里，
// 但它报错时会带上响应体（网关可能把收到的密钥写在里面），建客户端失败时会带上整份配置。
// 按已知的密钥值替换（含网址转义后的写法）
func redactAPIKey(err error, apiKey string) error {
	if err == nil || apiKey == "" {
		return err
	}
	msg := err.Error()
	redacted := strings.ReplaceAll(msg, apiKey, "<redacted>")
	if escaped := url.QueryEscape(apiKey); escaped != apiKey {
		redacted = strings.ReplaceAll(redacted, escaped, "<redacted>")
	}
	if redacted == msg {
		return err
	}
	return &redactedError{msg: redacted, err: err}
}
