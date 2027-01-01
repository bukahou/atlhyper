package channel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
)

// 类别按错误类型判：标过的直接用；超时、连不上按网络错误判；文字一样不影响
func TestErrorKindOf(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"nil":       {nil, ""},
		"标过的":       {fmt.Errorf("外层: %w", SendFailure(SendErrorAuth, errors.New("x"))), SendErrorAuth},
		"ctx 超时":    {fmt.Errorf("y: %w", context.DeadlineExceeded), SendErrorTimeout},
		"建连失败":      {&net.OpError{Op: "dial", Err: errors.New("connection refused")}, SendErrorUnreachable},
		"DNS":       {&net.DNSError{Err: "no such host", Name: "smtp.example.com"}, SendErrorUnreachable},
		"其它（文字像超时）": {errors.New("i/o timeout"), SendErrorOther},
	}
	for name, c := range cases {
		if got := ErrorKindOf(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
