package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
)

const testProgram = "https://client.example.com/oauth/app"

// fakePrograms 成员的外部程序那一侧的替身：令牌 → 成员。真的核对在 auth/programaccess 里测，整条往返在主控的测试里走
type fakePrograms struct {
	mu    sync.Mutex
	users map[string]*database.User
	// asked CallerFrom 每问一次调一次；返回新的样子（nil = 不能用了）
	asked func(times int) *database.User
	times int
}

type fakeTokenKey struct{}

func (f *fakePrograms) Protect(next http.Handler, _ int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := bearerToken(r)
		if f.users[token] == nil {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://atlhyper.example.com/.well-known/oauth-protected-resource/mcp"`)
			http.Error(w, "an access token is required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), fakeTokenKey{}, token)))
	})
}

func (f *fakePrograms) CallerFrom(ctx context.Context) (*programaccess.Caller, error) {
	token, ok := ctx.Value(fakeTokenKey{}).(string)
	if !ok {
		return nil, programaccess.ErrNoCaller
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	user := f.users[token]
	if f.asked != nil {
		f.times++
		user = f.asked(f.times)
	}
	if user == nil {
		return nil, programaccess.ErrNoCaller
	}
	return &programaccess.Caller{User: user, ProgramID: testProgram}, nil
}

const memberToken = "member-token-placeholder"

func member(level int) *database.User {
	return &database.User{ID: 31, DisplayName: "Dana", Upstream: "google", Kind: database.UserKindSocial, Role: level, Status: database.UserStatusActive}
}

// 成员凭签给程序的令牌：工具清单按他的等级；审计记成这个人，经由写着是哪个程序，令牌不在里面
func TestMember_CallsTools(t *testing.T) {
	h := newHarness(t, nil)
	h.programs.users[memberToken] = member(1)
	session := h.mustConnect(t, memberToken)
	if got, want := toolNames(t, session), []string{"big", "boom", "clusters", "detail", "status"}; !slices.Equal(got, want) {
		t.Errorf("1 级成员看到 %v, want %v", got, want)
	}
	callTool(t, session, "detail", map[string]any{"query": "q"})
	entries := h.audit.all()
	if len(entries) != 1 {
		t.Fatalf("审计 %d 条, want 1", len(entries))
	}
	entry := entries[0]
	if entry.UserID != 31 || entry.Username != "Dana (google)" || entry.Role != 1 || !entry.Success || entry.Source != auditSource || entry.IP != "127.0.0.1" {
		t.Errorf("成员调用的审计 = %+v", entry)
	}
	if !strings.Contains(entry.RequestBody, `"via":"oauth:`+testProgram+`"`) || strings.Contains(entry.RequestBody, memberToken) {
		t.Errorf("审计的经由应是哪个程序: %s", entry.RequestBody)
	}
}

// 工具动手之前再认一次人：外面拦过之后才降级、停用的，用现在的等级，或者不执行
func TestMember_CheckedAgainBeforeTheToolRuns(t *testing.T) {
	call := func(before *database.User) (*mcp.CallToolResult, int) {
		h := newHarness(t, nil)
		h.programs.users[memberToken] = member(1)
		session := h.mustConnect(t, memberToken)
		h.programs.times = 0
		h.programs.asked = func(times int) *database.User { // 第 1 次是这次请求进来时，第 2 次是工具动手之前
			if times == 1 {
				return member(1)
			}
			return before
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "detail", Arguments: map[string]any{"query": "q"}})
		if err != nil {
			t.Fatal(err)
		}
		return result, len(*h.seen)
	}
	for name, before := range map[string]*database.User{"降级了": member(0), "停用了": nil} {
		if result, ran := call(before); !result.IsError || ran != 0 {
			t.Errorf("%s：工具还是跑了（%d 次）%+v", name, ran, result)
		}
	}
	if result, ran := call(member(1)); result.IsError || ran != 1 {
		t.Errorf("对照：没变时照常（%d 次）%+v", ran, result)
	}
}

// 服务账号的令牌不经成员那一侧；没带令牌、别的令牌由那一侧回答（带着去哪里授权）；服务账号的令牌无效时也是
func TestTokens_WhoAnswers(t *testing.T) {
	h := newHarness(t, nil)
	h.programs.asked = func(int) *database.User { t.Error("服务账号的令牌交给了成员那一侧"); return nil }
	session := h.mustConnect(t, tokenLevel0)
	callTool(t, session, "status", map[string]any{})
	if entries := h.audit.all(); len(entries) != 1 || entries[0].UserID != 7 || !strings.Contains(entries[0].RequestBody, `"via":"token:`) {
		t.Errorf("服务账号调用的审计 = %+v", entries)
	}
	for name, authorization := range map[string]string{"没带": "", "不是 Bearer": "Basic dXNlcjpwYXNz", "不认识的": "Bearer placeholder", "吊销了的服务账号令牌": "Bearer atlp_placeholder-unknown-not-real"} {
		req := httptest.NewRequest(http.MethodPost, h.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.RequestURI = ""
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "resource_metadata=") {
			t.Errorf("%s：%d %q", name, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
	}
}

// 限次按人算：同一个成员的几个程序合在一起，别人不受影响
func TestMember_RateLimitIsPerMember(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.RateLimitPerMinute = 5 })
	h.programs.users[memberToken], h.programs.users["another-token"] = member(1), &database.User{ID: 32, Username: "bob", Kind: database.UserKindLocal, Role: 1, Status: 1}
	post := func(token string) int {
		req, _ := http.NewRequest(http.MethodPost, h.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for range 5 {
		if got := post(memberToken); got != http.StatusOK {
			t.Fatalf("没到上限：%d", got)
		}
	}
	if got := post(memberToken); got != http.StatusTooManyRequests {
		t.Errorf("过了上限：%d", got)
	}
	if got := post("another-token"); got != http.StatusOK {
		t.Errorf("别的成员：%d", got)
	}
}

var _ TokenAuthenticator = (*apitoken.Authenticator)(nil)
