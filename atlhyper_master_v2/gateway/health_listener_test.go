package gateway

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
)

type fakeListener struct{ serving atomic.Bool }

func (f *fakeListener) Serving() bool { return f.serving.Load() }

// 配了 MCP 入口时它在监听才算健康：没在监听 ⇒ /health 503；监听上了 ⇒ 200；没配 MCP 入口时照旧（阳性对照）
func TestHealth_ReflectsMCPEntry(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	health := func(h http.Handler) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
		return rec.Code
	}

	mcp := &fakeListener{}
	r := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
	r.SetMCPEntry(mcp)
	h := r.Handler()
	if got := health(h); got != http.StatusServiceUnavailable {
		t.Errorf("MCP 入口没在监听：/health = %d, want 503", got)
	}
	mcp.serving.Store(true)
	if got := health(h); got != http.StatusOK {
		t.Errorf("MCP 入口在监听：/health = %d, want 200", got)
	}

	plain := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
	if got := health(plain.Handler()); got != http.StatusOK {
		t.Errorf("没配 MCP 入口：/health = %d, want 200", got)
	}
}
