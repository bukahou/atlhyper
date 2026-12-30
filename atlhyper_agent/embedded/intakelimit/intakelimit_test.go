package intakelimit

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

func newLimit(t *testing.T) *limit {
	t.Helper()
	l, err := NewFactory().Create(t.Context(), extension.Settings{ID: component.NewID(extensionType)}, &Config{MaxRequests: 1})
	if err != nil {
		t.Fatal(err)
	}
	return l.(*limit)
}

// 满了的时候：HTTP 等一会儿，空出来就接着做，一直不空回 503；gRPC 当场回 UNAVAILABLE。做完的都让出来
func TestLimit(t *testing.T) {
	l := newLimit(t)
	wrap, err := l.GetHTTPHandler(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	handler, err := wrap(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(handler)
	defer web.Close()
	post := func() *http.Response {
		resp, err := http.Post(web.URL, "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp
	}

	options, err := l.GetGRPCServerOptions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(options...)
	grpc_health_v1.RegisterHealthServer(server, health.NewServer())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	call := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err := grpc_health_v1.NewHealthClient(conn).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
		return err
	}
	for range 5 { // 一个一个来，都收：做完的让出来了
		if resp := post(); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("空着的时候 %s", resp.Status)
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) { // 让出来比回答晚一点点
			if err := call(); err == nil {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("空着的时候 %v", err)
			}
		}
	}
	l.places <- struct{}{}
	if err := call(); status.Code(err) != codes.Unavailable {
		t.Errorf("满的时候 gRPC 回 %v", err)
	}
	if resp := post(); resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Errorf("一直满着 HTTP 回 %s", resp.Status)
	}
	time.AfterFunc(200*time.Millisecond, func() { <-l.places })
	if resp := post(); resp.StatusCode != http.StatusNoContent {
		t.Errorf("等一会儿就空出来的 %s", resp.Status)
	}
}

func TestConfig_NeedsALimit(t *testing.T) {
	if (&Config{}).Validate() == nil || (&Config{MaxRequests: 1}).Validate() != nil {
		t.Error("没有写最多几个的要不行")
	}
}
