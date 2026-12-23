package netcheck

import (
	"bytes"
	"context"
	"encoding/pem"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/rest"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func newTestClient(t *testing.T, config *rest.Config) *client {
	t.Helper()
	c, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*client)
}

// 连 TLS 端口：连上就断会让对方每次记一行握手失败；把握手做完再断不会。普通 HTTP 端口连上就断本来就不记
func TestDial_LeavesNoErrorOnTheOtherSide(t *testing.T) {
	c := newTestClient(t, &rest.Config{Host: "https://127.0.0.1:1", TLSClientConfig: rest.TLSClientConfig{Insecure: true}})
	run := func(start func(*httptest.Server), dial func(context.Context, string) error) string {
		logs := &lockedBuffer{}
		srv := httptest.NewUnstartedServer(http.NotFoundHandler())
		srv.Config.ErrorLog = log.New(logs, "", 0)
		start(srv)
		defer srv.Close()
		if err := dial(t.Context(), srv.Listener.Addr().String()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		return logs.String()
	}
	if got := run((*httptest.Server).StartTLS, c.DialTCP); got == "" {
		t.Error("对照没起作用：连上就断没有让 TLS 服务记错误")
	}
	if got := run((*httptest.Server).StartTLS, c.DialTLS); got != "" {
		t.Errorf("DialTLS 让对方记了：%s", got)
	}
	if got := run((*httptest.Server).Start, c.DialTCP); got != "" {
		t.Errorf("DialTCP 让普通 HTTP 服务记了：%s", got)
	}
}

// 对方接了连接却不说话：DialTLS 不会卡过时限，仍算连上（TCP 是通的）
func TestDialTLS_SilentPeer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(io.Discard, conn)
	}()
	c := newTestClient(t, &rest.Config{Host: "https://127.0.0.1:1", TLSClientConfig: rest.TLSClientConfig{Insecure: true}})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if err := c.DialTLS(ctx, ln.Addr().String()); err != nil {
		t.Errorf("TCP 连上了，不该算失败：%v", err)
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("卡了 %v", took)
	}
}

// 直连某一台 API server：带着同一个身份，证书按平时用的地址核对；exclude 放在查询串里；每次新建连接
func TestGetAPIServer(t *testing.T) {
	type seen struct{ auth, path, query, remote string }
	var got []seen
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, seen{r.Header.Get("Authorization"), r.URL.Path, r.URL.RawQuery, r.RemoteAddr})
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	// 平时用的地址是 example.com（测试服务器的证书里有它），直连的是 127.0.0.1 这一台
	c := newTestClient(t, &rest.Config{Host: "https://example.com", BearerToken: "t", TLSClientConfig: rest.TLSClientConfig{CAData: ca}})
	for _, exclude := range []string{"", "etcd"} {
		if status, err := c.GetAPIServer(t.Context(), srv.Listener.Addr().String(), "/livez", exclude); err != nil || status != http.StatusInternalServerError {
			t.Fatalf("状态码 %d，错误 %v", status, err)
		}
	}
	if len(got) != 2 || got[0].auth != "Bearer t" || got[0].path != "/livez" || got[0].query != "" || got[1].query != "exclude=etcd" || got[0].remote == got[1].remote {
		t.Errorf("收到的请求：%+v", got)
	}
}
