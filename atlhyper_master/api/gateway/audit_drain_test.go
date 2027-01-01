package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// slowAudit 每写一条审计都要一会儿；done 数写完的
type slowAudit struct {
	database.AuditRepository
	takes time.Duration
	done  atomic.Int32
}

func (a *slowAudit) Create(ctx context.Context, _ *database.AuditLog) error {
	select {
	case <-time.After(a.takes):
		a.done.Add(1)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// 停机等进行中的审计写完再返回（之后要关库）；停机之后才收尾的请求当场写，不再放到后台
func TestServerStop_WaitsForAuditWrites(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	audit := &slowAudit{takes: 200 * time.Millisecond}
	router := NewRouter(svc, &database.DB{Audit: audit}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
	s := &Server{router: router, httpServer: &http.Server{Handler: router.Handler()}}
	issueToken := func() {
		req := httptest.NewRequest(http.MethodPost, "/api/v2/admin/service-accounts/7/tokens", strings.NewReader(`{"name":"ci"}`))
		req.Header.Set("Authorization", testBearer(4))
		s.httpServer.Handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	for range 3 {
		issueToken()
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if n := audit.done.Load(); n != 3 {
		t.Fatalf("停机返回时写完 %d 条，应为 3", n)
	}
	issueToken()
	if n := audit.done.Load(); n != 4 {
		t.Errorf("停机之后收尾的那一条应当场写完：%d", n)
	}
}

// 审计一直写不完：等到上限就返回并说没写完，不一直卡住停机
func TestAuditDrain_GivesUpAtLimit(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	router := NewRouter(svc, &database.DB{Audit: &slowAudit{takes: 2 * time.Second}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
	h := router.Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/v2/admin/service-accounts/7/tokens", strings.NewReader(`{"name":"ci"}`))
	req.Header.Set("Authorization", testBearer(4))
	h.ServeHTTP(httptest.NewRecorder(), req)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := router.audits.Drain(ctx); err == nil {
		t.Error("没写完应说出来")
	}
}
