package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	accountHandler "AtlHyper/atlhyper_master_v2/gateway/handler/account"
)

// programsOff 没打开 MCP 入口时的样子（真的那一套在主控的测试里走）
type programsOff struct{ accountHandler.Programs }

func (programsOff) Enabled() bool           { return false }
func (programsOff) Endpoint() string        { return "" }
func (programsOff) Register(*http.ServeMux) {}
func (programsOff) Connections(context.Context, int64) ([]programaccess.Connection, error) {
	return nil, nil
}
func (programsOff) DisconnectAll(context.Context, int64) error { return nil }
func (programsOff) Continue(context.Context, string, int64) (*programaccess.Step, error) {
	return nil, programaccess.ErrNotEnabled
}

// issuerStub 授权的几处：读得到请求体的长度
type issuerStub struct{}

func (issuerStub) Register(mux *http.ServeMux) {
	mux.HandleFunc("/oauth/", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		}
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(http.ResponseWriter, *http.Request) {})
}

func door(mcp http.Handler) http.Handler {
	return newProgramDoor(ProgramDoorConfig{MCP: mcp, Issuer: issuerStub{}, ClientIPHeader: "CF-Connecting-IP"})
}

// 没打开时：哪个地址都是 404 与一句话，⛔ 不给网页（程序会把一页 HTML 当成回答）
func TestProgramDoor_Off(t *testing.T) {
	h := frontDoor(testRouter(t), door(nil), pagesStub)
	for _, c := range []struct{ method, path string }{{"POST", "/mcp"}, {"GET", "/mcp"}, {"GET", "/.well-known/oauth-protected-resource"}, {"GET", "/oauth/authorize"}, {"POST", "/oauth/token"}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader("{}")))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not enabled") {
			t.Errorf("%s %s：%d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

// 打开时：认不得的地址是 404（⛔ 不落到网页）；授权的几处请求体有上限
func TestProgramDoor_PathsAndBodies(t *testing.T) {
	h := frontDoor(testRouter(t), door(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })), pagesStub)
	ask := func(method, path string, size int) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(strings.Repeat("x", size))))
		if strings.HasPrefix(rec.Body.String(), "page ") {
			t.Errorf("%s 落到了网页", path)
		}
		return rec.Code
	}
	for path, want := range map[string]int{"/mcp": 200, "/mcp/": 404, "/.well-known/openid-configuration": 404, "/.well-known/oauth-authorization-server": 200} {
		if got := ask(http.MethodPost, path, 0); got != want {
			t.Errorf("%s：%d，应为 %d", path, got, want)
		}
	}
	if got := ask(http.MethodPost, "/oauth/token", 1000); got != http.StatusOK {
		t.Errorf("平常大小的请求体：%d", got)
	}
	if got := ask(http.MethodPost, "/oauth/token", maxAuthorizationBodyBytes+1); got != http.StatusRequestEntityTooLarge {
		t.Errorf("太长的请求体：%d", got)
	}
}

// 限次按来源地址：人的浏览器来的授权端点紧；程序来的两处要容得下很多人共用一个地址 —— 一个人量的上限（每分钟 120 次）的十倍也不挡。
// 几处各算各的，也不占接口的额度；被挡的带 Retry-After
func TestProgramDoor_Limits(t *testing.T) {
	h := frontDoor(testRouter(t), door(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), pagesStub)
	from := func(address, path string, times int) (last *httptest.ResponseRecorder) {
		for range times {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.Header.Set("CF-Connecting-IP", address)
			last = httptest.NewRecorder()
			h.ServeHTTP(last, req)
		}
		return last
	}
	limited := from("203.0.113.7", "/oauth/authorize", authorizePerMinute+1)
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" || !strings.Contains(limited.Body.String(), "temporarily_unavailable") {
		t.Errorf("授权端点：%d %v %s", limited.Code, limited.Header(), limited.Body)
	}
	if got := from("203.0.113.8", "/oauth/authorize", 1); got.Code != http.StatusOK {
		t.Errorf("别的地址不受影响：%d", got.Code)
	}
	for _, path := range []string{"/oauth/token", "/mcp"} {
		if got := from("203.0.113.7", path, 1200); got.Code != http.StatusOK {
			t.Errorf("%s：很多人共用一个地址时被挡了（%d）", path, got.Code)
		}
	}
	if got := from("203.0.113.7", "/oauth/token", 1); got.Code != http.StatusTooManyRequests {
		t.Errorf("令牌端点也有上限：%d", got.Code)
	}
	if got := from("203.0.113.7", "/mcp", mcpPerMinute); got.Code != http.StatusTooManyRequests {
		t.Errorf("MCP 地址在认人之前也有上限：%d", got.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/me", nil)
	req.Header.Set("CF-Connecting-IP", "203.0.113.7")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("程序用掉了接口的额度：%d", rec.Code)
	}
}

// 整个端口的写超时比一次工具调用短：MCP 入口自己放宽得了（经过固定的响应头、压缩、限次几层，仍拿得到底层连接）
func TestProgramDoor_CanOutlastTheWriteTimeout(t *testing.T) {
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Extend") != "" {
			if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Errorf("放宽不了：%v", err)
			}
		}
		time.Sleep(600 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"`+strings.Repeat("x", 4000)+`"}`)
	})
	srv := httptest.NewUnstartedServer(frontDoor(http.NotFoundHandler(), door(slow), pagesStub))
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	defer srv.Close()
	ask := func(extend string) error {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", nil)
		req.Header.Set("X-Extend", extend)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.ReadAll(resp.Body)
		return err
	}
	if ask("") == nil {
		t.Error("对照：不放宽时应当断在半路")
	}
	if err := ask("yes"); err != nil {
		t.Errorf("放宽之后：%v", err)
	}
}
