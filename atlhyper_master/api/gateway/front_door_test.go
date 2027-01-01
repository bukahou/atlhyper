package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
)

// pagesStub 代替网页：说一声请求到了网页这一边
var pagesStub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	_, _ = io.WriteString(w, "page "+r.URL.Path)
})

// programsStub 代替外部程序那一侧
var programsStub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	_, _ = io.WriteString(w, "program "+r.URL.Path)
})

// machinesStub 代替机器那一侧
var machinesStub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	_, _ = io.WriteString(w, "machine "+r.URL.Path)
})

// chattingAI 对话答两句，第二句要等 release
type chattingAI struct {
	ai.AIService
	release chan struct{}
}

func (c chattingAI) Chat(context.Context, *ai.ChatRequest) (<-chan *ai.ChatChunk, error) {
	ch := make(chan *ai.ChatChunk)
	go func() {
		defer close(ch)
		ch <- &ai.ChatChunk{Type: "text", Content: "first"}
		<-c.release
		ch <- &ai.ChatChunk{Type: "text", Content: "last"}
	}()
	return ch, nil
}

// 同一个端口：/api/ 与 /health 归接口（网页改不了它们的规矩），程序与机器直接来的几处各归自己那一侧（⛔ 网页接不走），其余归网页（允许页是网页的一页）；
// 几边都带固定的几个响应头
func TestFrontDoor_WhoAnswers(t *testing.T) {
	h := frontDoor(testRouter(t), programsStub, machinesStub, pagesStub)
	for _, path := range []string{"/mcp", "/mcp/", "/mcp/x", "/oauth/authorize", "/oauth/token", "/oauth/none", "/.well-known/oauth-authorization-server",
		"/.well-known/oauth-protected-resource/mcp", "/.well-known/openid-configuration", "/.well-known/security.txt", "/%6dcp"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if !strings.HasPrefix(rec.Body.String(), "program ") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s 应归外部程序那一侧，得到 %s", path, rec.Body)
		}
	}
	for _, path := range []string{"/ingest", "/ingest/v1/metrics", "/ingest/none", "/machines", "/machines/install.sh", "/%6dachines/x"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if !strings.HasPrefix(rec.Body.String(), "machine ") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s 应归机器那一侧，得到 %s", path, rec.Body)
		}
	}
	for path, page := range map[string]bool{
		"/ingestx": true, "/machinesx": true, "/infra/machines/backup-01": true,
		"/connect": true, "/connect?request=x": true, "/mcpx": true, "/oauthx": true, "/well-known": true,
		"/": true, "/services/shop/checkout": true, "/_next/static/a.js": true, "/apiary": true, "/api": true, "/healthz": true, "/health/x": true, "/web-version": true,
		"/health": false, "/api/v2/auth/me": false, "/api/v2/no-such": false, "/api/github/connection": false, "/api/other": false, "/%61pi/v2/auth/me": false,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := strings.HasPrefix(rec.Body.String(), "page "); got != page {
			t.Errorf("%s 归网页 = %v，要 %v（%s）", path, got, page, rec.Body)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s 没带固定的响应头：%v", path, rec.Header())
		}
	}
}

// 打开网页、加载静态文件不占接口的限流额度
func TestFrontDoor_PagesAreNotCounted(t *testing.T) {
	old := config.GlobalConfig.Server.RateLimitPerMinute
	config.GlobalConfig.Server.RateLimitPerMinute = 5
	t.Cleanup(func() { config.GlobalConfig.Server.RateLimitPerMinute = old })
	h := frontDoor(testRouter(t), programsStub, machinesStub, pagesStub)
	status := func(path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code
	}
	for range 50 {
		status("/services")
	}
	if got := status("/api/v2/auth/me"); got != http.StatusOK {
		t.Errorf("网页用掉了接口的额度：%d", got)
	}
	last := 0
	for range 10 {
		last = status("/api/v2/auth/me")
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("接口自己的限流没生效：%d", last)
	}
}

// 接口的回应大的才压，解开后与不压时一样
func TestFrontDoor_CompressesReplies(t *testing.T) {
	big := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"text": strings.Repeat("checkout ", 500)})
	})
	h := frontDoor(big, programsStub, machinesStub, pagesStub)
	ask := func(encoding string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/clusters", nil)
		req.Header.Set("Accept-Encoding", encoding)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	plain, packed := ask("identity"), ask("gzip")
	if packed.Header().Get("Content-Encoding") != "gzip" || packed.Body.Len() >= plain.Body.Len() {
		t.Fatalf("没有压：%v %d 字节", packed.Header(), packed.Body.Len())
	}
	zr, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := io.ReadAll(zr); err != nil || !bytes.Equal(opened, plain.Body.Bytes()) {
		t.Errorf("解开后不一样（%v）", err)
	}
}

// AI 对话经过全部中间件，说一句到一句，不攒
func TestFrontDoor_ChatArrivesSentenceBySentence(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	release := make(chan struct{})
	r := NewRouter(svc, &database.DB{Audit: stubAudit{}}, chattingAI{release: release}, nil, stubGitHub{}, stubSessions{svc: svc})
	srv := httptest.NewServer(frontDoor(r.Handler(), programsStub, machinesStub, pagesStub))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v2/ai/chat", strings.NewReader(`{"conversationId":1,"clusterId":"c","message":"why"}`))
	req.Header.Set("Authorization", testBearer(3))
	req.Header.Set("Accept-Encoding", "gzip, br")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make([]byte, 512)
	n, err := resp.Body.Read(first)
	close(release)
	if resp.StatusCode != http.StatusOK || err != nil || !strings.Contains(string(first[:n]), `"first"`) || strings.Contains(string(first[:n]), `"last"`) {
		t.Fatalf("第一句：%d %q %v", resp.StatusCode, first[:n], err)
	}
	if rest, err := io.ReadAll(resp.Body); err != nil || !strings.Contains(string(rest), `"last"`) {
		t.Errorf("后面的：%q %v", rest, err)
	}
}
