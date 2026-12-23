package middleware

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"

	"AtlHyper/common/logger"
)

// spanCapture 出口的替身：记下每条记录的级别与 ctx 里的段
type spanCapture struct {
	mu    sync.Mutex
	spans []trace.SpanContext
	msgs  []string
}

func (c *spanCapture) Enabled(context.Context, slog.Level) bool { return true }
func (c *spanCapture) Handle(ctx context.Context, r slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spans = append(c.spans, trace.SpanContextFromContext(ctx))
	c.msgs = append(c.msgs, r.Message)
	return nil
}
func (c *spanCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *spanCapture) WithGroup(string) slog.Handler      { return c }

// 请求日志用请求的 ctx 写：外层记了段时，发到出口的那一条带着这个段；GET 成功只记调试级别，不发
func TestLogging_RequestLogCarriesSpan(t *testing.T) {
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "info", Format: "text", Output: &buf})
	capture := &spanCapture{}
	logger.SetExport(capture)
	t.Cleanup(func() {
		logger.SetExport(nil)
		logger.Init(logger.Config{})
	})

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{0xaa, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		SpanID:  trace.SpanID{0xbb, 1, 2, 3, 4, 5, 6, 7},
	})
	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	post := httptest.NewRequest(http.MethodPost, "/api/v2/things", nil)
	h.ServeHTTP(httptest.NewRecorder(), post.WithContext(trace.ContextWithSpanContext(post.Context(), sc)))
	get := httptest.NewRequest(http.MethodGet, "/api/v2/things", nil)
	h.ServeHTTP(httptest.NewRecorder(), get.WithContext(trace.ContextWithSpanContext(get.Context(), sc)))

	if len(capture.spans) != 1 || capture.msgs[0] != "HTTP 请求" {
		t.Fatalf("写请求发一条、GET 成功不发：%v", capture.msgs)
	}
	if capture.spans[0].TraceID() != sc.TraceID() || capture.spans[0].SpanID() != sc.SpanID() {
		t.Errorf("请求日志应带上请求的段：%v", capture.spans[0])
	}
	if !bytes.Contains(buf.Bytes(), []byte("status=201")) {
		t.Errorf("stdout 照旧：%q", buf.String())
	}
}

// 看的人先走了（切走页面、关掉标签页），处理因此中断：记 499，不算服务端出错；其余照处理函数给的
func TestLogging_ClientGone(t *testing.T) {
	for _, c := range []struct {
		name     string
		canceled bool
		status   int
		want     int
	}{
		{"走了，处理回 500", true, http.StatusInternalServerError, StatusClientClosedRequest},
		{"走了，处理回 504", true, http.StatusGatewayTimeout, StatusClientClosedRequest},
		{"走了，参数本来就不对", true, http.StatusBadRequest, http.StatusBadRequest},
		{"走了，已经处理完", true, http.StatusOK, http.StatusOK},
		{"没走，服务端出错", false, http.StatusInternalServerError, http.StatusInternalServerError},
		{"没走，上游超时", false, http.StatusGatewayTimeout, http.StatusGatewayTimeout},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h := Logging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if c.canceled {
					cancel()
				}
				w.WriteHeader(c.status)
			}))
			rec := httptest.NewRecorder() // 外层（收请求的段）看到的就是写到这里的状态码
			h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v2/observe/traces", nil))
			if rec.Code != c.want {
				t.Errorf("状态码 %d，要 %d", rec.Code, c.want)
			}
		})
	}
}

// 处理函数自己设的时限到了不是看的人走了
func TestLogging_HandlerDeadline(t *testing.T) {
	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		<-ctx.Done()
		w.WriteHeader(http.StatusGatewayTimeout)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces", nil))
	if rec.Code != http.StatusGatewayTimeout {
		t.Errorf("状态码 %d", rec.Code)
	}
}

// 等了很久才断开的：多半是等到时限了（页面自己的时限、代理的时限），服务端就是没答上来，照处理函数给的记
func TestResponseWriter_WaitedTooLong(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		waited time.Duration
		want   int
	}{
		{time.Second, StatusClientClosedRequest},
		{patientFor - time.Millisecond, StatusClientClosedRequest},
		{patientFor, http.StatusGatewayTimeout},
		{40 * time.Second, http.StatusGatewayTimeout},
	} {
		rec := httptest.NewRecorder()
		rw := &responseWriter{ResponseWriter: rec, ctx: gone, waited: func() time.Duration { return c.waited }, statusCode: http.StatusOK}
		rw.WriteHeader(http.StatusGatewayTimeout)
		if rec.Code != c.want {
			t.Errorf("等了 %v 才断开：%d，要 %d", c.waited, rec.Code, c.want)
		}
	}
}
