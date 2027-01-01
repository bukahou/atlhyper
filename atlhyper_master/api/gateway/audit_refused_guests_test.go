package gateway

import (
	"net/http"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/store/database"
)

// 每一条要登录、要审计的写接口，没登录的人各来一次：合在一起按来源限，逐条记 10 次，其余合成一条、一次不少。
// 等级不够的（登录着的）照旧每次都记
func TestRoutes_GuestRefusalsAreFolded(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	for who, userID := range map[string]int64{"没登录的": 0, "0 级的": 1} {
		audit := &recordingAudit{records: make(chan *database.AuditLog, 1000)}
		r := NewRouter(svc, &database.DB{Audit: audit}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
		r.SetPrograms(programsOff{}, nil)
		h := r.Handler()
		called := 0
		for _, s := range r.specs {
			if s.method == http.MethodGet || !s.audited || s.perm == "" && (!s.signedIn || userID != 0) {
				continue
			}
			called++
			if got := call(t, h, s.method, probePath(s.path), userID); got != http.StatusUnauthorized && got != http.StatusForbidden {
				t.Fatalf("%s %s %s = %d", who, s.method, s.path, got)
			}
		}
		if err := r.audits.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		close(audit.records)
		single, folded := 0, 0
		for entry := range audit.records {
			if entry.FoldedCount == 0 {
				single++
			} else if folded = entry.FoldedCount; entry.Action != "refuse" || entry.Resource != "guest_write" || entry.ErrorMessage != middleware.CodeLoginRequired {
				t.Errorf("合起来的那一条 %+v", entry)
			}
		}
		wantSingle := called
		if userID == 0 {
			wantSingle = 10
		}
		if called < 60 || single != wantSingle || single+folded != called {
			t.Errorf("%s各来一次，共 %d 次：逐条记了 %d 次、合起来 %d 次，应当逐条 %d 次", who, called, single, folded, wantSingle)
		}
	}
}
