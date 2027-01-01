package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// auditBook 记下写了哪些
type auditBook struct {
	mu      sync.Mutex
	entries []*database.AuditLog
}

func (b *auditBook) Create(_ context.Context, log *database.AuditLog) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = append(b.entries, log)
	return nil
}

func (b *auditBook) take() []*database.AuditLog {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.entries
	b.entries = nil
	return out
}

// refusedRoute 一条要登录的写接口；调 times 次，返回写了几条审计
func refusedRoute(a *AuditRecorder, config AuditConfig) func(from string, p *Principal, times int) {
	h := a.Record(config)(RequireSignedIn(func(w http.ResponseWriter, _ *http.Request) {}))
	return func(from string, p *Principal, times int) {
		for range times {
			req := httptest.NewRequest(http.MethodPost, "/api/v2/user/delete", nil)
			req.Header.Set("X-Client", from)
			if p != nil {
				req = req.WithContext(WithPrincipal(req.Context(), *p))
			}
			h(httptest.NewRecorder(), req)
		}
	}
}

// 没登录的人不停地试：每分钟一个来源逐条记 10 次、合计 60 次，超出的过十分钟合成一条、写着多少次与从什么时候起；
// 登录着的人与不登录就能来的入口每次都记
func TestAudit_GuestRefusalsAreFolded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute))) // 从整分钟开始
		book := &auditBook{}
		a := NewAuditRecorder(book, "X-Client")
		call := refusedRoute(a, AuditConfig{Action: "delete", Resource: "user", NeedsLogin: true})
		wrote := func() []*database.AuditLog { synctest.Wait(); return book.take() }

		started := time.Now()
		call("203.0.113.7", nil, 200)
		if got := wrote(); len(got) != 10 || got[0].StatusCode != http.StatusUnauthorized || got[0].Success || got[0].IP != "203.0.113.7" {
			t.Errorf("一个来源 200 次写了 %d 条", len(got))
		}
		for i := range 300 { // 同一段 IPv6 /64 换着地址还是一个来源
			call(fmt.Sprintf("2001:db8:1:2::%x", i+1), nil, 1)
		}
		if got := wrote(); len(got) != 10 {
			t.Errorf("同一段 /64 换着地址 300 次写了 %d 条", len(got))
		}
		for i := range 200 {
			call(fmt.Sprintf("198.51.100.%d", i+1), nil, 1)
		}
		if got := wrote(); len(got) != 40 {
			t.Errorf("很多个来源一起来，合计写了 %d 条，应当再写 40 条", len(got))
		}
		alice := &Principal{UserID: 7, Name: "alice", Kind: database.UserKindLocal, SessionID: "s"}
		call("203.0.113.7", alice, 100)
		if got := wrote(); len(got) != 100 {
			t.Errorf("登录着的人 100 次写了 %d 条", len(got))
		}
		refusedRoute(a, AuditConfig{Action: "login", Resource: "user"})("203.0.113.7", nil, 100)
		if got := wrote(); len(got) != 100 {
			t.Errorf("不登录就能来的入口 100 次写了 %d 条", len(got))
		}

		time.Sleep(time.Minute) // 下一分钟重新数
		call("203.0.113.7", nil, 11)
		if got := wrote(); len(got) != 10 {
			t.Errorf("下一分钟写了 %d 条", len(got))
		}
		time.Sleep(foldGuestRefusalsEvery - time.Minute - time.Second)
		if got := wrote(); len(got) != 0 {
			t.Errorf("还没到十分钟就合了：%d 条", len(got))
		}
		time.Sleep(time.Second)
		got := wrote()
		if len(got) != 1 {
			t.Fatalf("合成了 %d 条", len(got))
		}
		if f := got[0]; f.FoldedCount != 190+290+160+1 || !f.Timestamp.Equal(started) || f.DurationMs != foldGuestRefusalsEvery.Milliseconds() || f.Success ||
			f.StatusCode != 401 || f.Action != "refuse" || f.Resource != "guest_write" || f.UserID != 0 || f.IP != "" || f.Target != nil {
			t.Errorf("合起来的那一条 %+v", f)
		}
		time.Sleep(time.Hour)
		if got := wrote(); len(got) != 0 {
			t.Errorf("没有新的就不再写：%d 条", len(got))
		}
	})
}

// 停机时还攒着的一起写，不丢；不再等十分钟
func TestAudit_FoldedRefusalsAreWrittenOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		book := &auditBook{}
		a := NewAuditRecorder(book, "X-Client")
		refusedRoute(a, AuditConfig{Action: "delete", Resource: "user", NeedsLogin: true})("203.0.113.7", nil, 25)
		if err := a.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		folded := 0
		for _, entry := range book.take() {
			folded += entry.FoldedCount
		}
		if folded != 15 {
			t.Errorf("停机时写了合起来的 %d 次，应为 15", folded)
		}
	})
}
