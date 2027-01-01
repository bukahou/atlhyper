package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/probe"
)

// 每次探测记下回应的 Server 头与媒体类型：网关自己回的 404（text/plain、网关的 Server）与应用回的（application/json、
// 没有 Server 头）分得开；Server 头截到 maxHeaderValue 字节；没收到回应时两项都空
func TestProbe_RecordsWhoResponded(t *testing.T) {
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "gw-a")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer gateway.Close()
	r := newHTTPProber(5*time.Second, trusting(gateway)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, gateway), "/.well-known/x")
	if r.StatusCode != http.StatusNotFound || r.Server != "gw-a" || r.ContentType != "text/plain" {
		t.Fatalf("网关回的：%+v", r)
	}

	app := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Server"] = nil // 应用不带 Server 头
		w.Header().Set("Content-Type", "Application/JSON; charset=UTF-8")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer app.Close()
	r = newHTTPProber(5*time.Second, trusting(app)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, app), "/.well-known/x")
	if r.StatusCode != http.StatusOK || r.Server != "" || r.ContentType != "application/json" {
		t.Fatalf("应用回的：%+v", r)
	}

	long := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", strings.Repeat("网", 40)) // 120 字节
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer long.Close()
	r = newHTTPProber(5*time.Second, trusting(long)).Probe(context.Background(), probe.SchemeHTTPS, hostOf(t, long), "/")
	if len(r.Server) > maxHeaderValue || !strings.HasPrefix(strings.Repeat("网", 40), r.Server) || r.Server == "" || r.ContentType != "" {
		t.Fatalf("截短且不切断一个字、没有内容类型为空：%q %q", r.Server, r.ContentType)
	}
}

func TestMediaType(t *testing.T) {
	cases := map[string]string{"": "", "text/html": "text/html", "Text/HTML; charset=utf-8": "text/html", "bogus;;=": "bogus"}
	for raw, want := range cases {
		h := http.Header{}
		if raw != "" {
			h.Set("Content-Type", raw)
		}
		if got := mediaType(h); got != want {
			t.Errorf("%q → %q, want %q", raw, got, want)
		}
	}
}
