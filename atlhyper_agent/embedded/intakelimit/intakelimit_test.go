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
	l.RefuseAboveMiB, l.heap = 1, func() uint64 { return 2 << 20 }
	if err := call(); status.Code(err) != codes.Unavailable {
		t.Errorf("内存过线了 gRPC 回 %v", err)
	}
	l.RefuseAboveMiB = 0
	if !l.places.TryAcquire(1) {
		t.Fatal("空着的时候占不到")
	}
	if err := call(); status.Code(err) != codes.Unavailable {
		t.Errorf("满的时候 gRPC 回 %v", err)
	}
	if resp := post(); resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Errorf("一直满着 HTTP 回 %s", resp.Status)
	}
	time.AfterFunc(200*time.Millisecond, func() { l.places.Release(1) })
	if resp := post(); resp.StatusCode != http.StatusNoContent {
		t.Errorf("等一会儿就空出来的 %s", resp.Status)
	}
}

// 内存到线了两个口都当场不收，不等；下来了接着收
func TestLimit_RefusesWhenMemoryIsHigh(t *testing.T) {
	l := newLimit(t)
	l.RefuseAboveMiB = 100
	used := uint64(100 << 20)
	l.heap = func() uint64 { return used }
	wrap, _ := l.GetHTTPHandler(t.Context())
	handler, _ := wrap(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	post := func() int {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
		return w.Code
	}
	if got := post(); got != http.StatusNoContent {
		t.Errorf("没有过线：%d", got)
	}
	used++
	start := time.Now()
	if got := post(); got != http.StatusServiceUnavailable || time.Since(start) > waitForPlace/2 {
		t.Errorf("过线了：%d，等了 %s", got, time.Since(start))
	}
	if real := heapInUse(); real < 100<<10 || real > 10<<30 {
		t.Errorf("量到的 %d 不像是堆的大小", real)
	}
}

// 还没有过线，但再收一个解开之后会过的，先不收；手里的做完、让出来之后又收
func TestTake_CountsWhatIsComing(t *testing.T) {
	l := newLimit(t)
	l.RefuseAboveMiB, l.CeilingMiB, l.heap = 100, 200, func() uint64 { return 90 << 20 }
	small, ok := l.take(6 << 20) // 48
	if !ok {
		t.Fatal("装得下的不收")
	}
	if _, ok := l.take(8 << 20); ok { // 90+48+64 > 200
		t.Error("两个加起来装不下的也收了")
	}
	small()
	again, ok := l.take(8 << 20)
	if !ok {
		t.Fatal("让出来之后还不收")
	}
	again()
	if left := l.coming.Load(); left != 0 {
		t.Errorf("做完之后还记着 %d", left)
	}
	if _, ok := newLimit(t).take(1 << 40); !ok {
		t.Error("没有写上限的不该看内存")
	}
}

func TestSizeOf(t *testing.T) {
	for _, c := range []struct {
		size     int64
		encoding string
		want     int64
	}{{4 << 20, "", 4 << 20}, {60 << 10, "gzip", 600 << 10}, {4 << 20, "gzip", 20 << 20}, {4 << 20, "identity", 4 << 20}, {30 << 20, "", 20 << 20}, {-1, "", 20 << 20}} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.ContentLength = c.size
		r.Header.Set("Content-Encoding", c.encoding)
		if got := sizeOf(r); got != c.want {
			t.Errorf("%+v：按 %d 算", c, got)
		}
	}
}

func TestConfig_NeedsALimit(t *testing.T) {
	if (&Config{}).Validate() == nil || (&Config{MaxRequests: 1}).Validate() != nil {
		t.Error("没有写最多几个的要不行")
	}
}
