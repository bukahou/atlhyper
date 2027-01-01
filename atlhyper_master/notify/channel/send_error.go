package channel

import (
	"context"
	"errors"
	"net"
)

// 发送失败的类别：存进送达记录、经接口给页面（页面按类别写成话，原文只在展开时看）。
// 按错误的类型归类，不看文字
const (
	SendErrorTimeout     = "timeout"     // 对端没在时限内回话
	SendErrorUnreachable = "unreachable" // 连不上（地址解析、建连、TLS 握手）
	SendErrorRejected    = "rejected"    // 对端收到了但拒绝（HTTP 非 200、SMTP 拒收）
	SendErrorAuth        = "auth"        // 认证没过（SMTP 用户名 / 密码）
	SendErrorConfig      = "config"      // 本地配置有问题（地址写错、要求 TLS 而对端不支持）
	SendErrorOther       = "other"
)

// SendError 带类别的发送错误；Err 是已抹掉凭据的说明
type SendError struct {
	Kind string
	Err  error
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

// sendFailure 给错误标上类别；err 为 nil 时返回 nil
func sendFailure(kind string, err error) error {
	if err == nil {
		return nil
	}
	return &SendError{Kind: kind, Err: err}
}

// ErrorKindOf 发送错误的类别：发送器标过的直接用；没标过的按网络错误的类型判
func ErrorKindOf(err error) string {
	if err == nil {
		return ""
	}
	var se *SendError
	if errors.As(err, &se) {
		return se.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return SendErrorTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return SendErrorTimeout
	}
	var opErr *net.OpError
	var dnsErr *net.DNSError
	if errors.As(err, &opErr) || errors.As(err, &dnsErr) {
		return SendErrorUnreachable
	}
	return SendErrorOther
}
