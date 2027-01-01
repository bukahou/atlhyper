package channel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 类别按错误类型判：标过的直接用；超时、连不上按网络错误判；文字一样不影响
func TestErrorKindOf(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"nil":       {nil, ""},
		"标过的":       {fmt.Errorf("外层: %w", sendFailure(SendErrorAuth, errors.New("x"))), SendErrorAuth},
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

// Slack 返回非 200 算对端拒绝；连不上的地址算连不上
func TestSlackSend_ErrorKinds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("invalid_token"))
	}))
	defer srv.Close()
	err := NewSlackNotifier(srv.URL+"/services/T/B/X").Send(context.Background(), &Message{Subject: "s", Body: "b"})
	if ErrorKindOf(err) != SendErrorRejected {
		t.Errorf("403 应为 rejected：%v", err)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	addr := closed.URL
	closed.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = NewSlackNotifier(addr+"/services/T/B/X").Send(ctx, &Message{Subject: "s", Body: "b"})
	if k := ErrorKindOf(err); k != SendErrorUnreachable && k != SendErrorTimeout {
		t.Errorf("连不上的地址应为 unreachable：%q %v", k, err)
	}
}
