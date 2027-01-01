// Package programaccesstest 测试里的外部程序：说明文件放在本机的假站上（⛔ 不连外网），连接用官方 MCP 开发包的客户端走完整的往返。
package programaccesstest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/clientmeta/clientmetatest"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/store/database"
)

// RootKey 占位的根密钥
const RootKey = "program-access-test-root-key-placeholder"

// TrustedPrefix 假站上的程序都在这个前缀下
const TrustedPrefix = "https://client.example.test/oauth/"

// Program 一个外部程序：说明文件的网址、自称的名字、回调地址
type Program struct{ ID, ClaimedName, Callback string }

var (
	// Web 网页版的：回调是它自己的网站
	Web = Program{TrustedPrefix + "web", "Example Assistant", "https://assistant.example.test/api/callback"}
	// Desktop 装在电脑上的：回调到本机，端口每次不同（说明文件里不写端口）
	Desktop = Program{TrustedPrefix + "desktop", "Example CLI", "http://localhost:53682/callback"}
)

// Off 没打开 MCP 入口的那一种：只有断开与清除能用
func Off(t testing.TB, db *database.DB) *programaccess.ProgramAccess {
	t.Helper()
	programs, err := programaccess.NewProgramAccess(programaccess.Config{DB: db.Conn, Dialect: db.Engine.KernelDialects().ProgramAccess, Users: db.User, Waiting: db.MCPRequests, RootKey: RootKey})
	if err != nil {
		t.Fatal(err)
	}
	return programs
}

// ServeDocuments 起一个假站放上面两个程序的说明文件；返回的交给 programaccess.Config 的 Transport
func ServeDocuments(t testing.TB) programaccess.DocumentTransport {
	t.Helper()
	site := clientmetatest.NewServer(t)
	site.Handle(func(w http.ResponseWriter, r *http.Request) {
		for p, redirect := range map[Program]string{Web: Web.Callback, Desktop: "http://localhost/callback"} {
			if strings.HasSuffix(p.ID, r.URL.Path) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"client_id": p.ID, "client_name": p.ClaimedName, "redirect_uris": []string{redirect},
					"grant_types": []string{"authorization_code", "refresh_token"}, "token_endpoint_auth_method": "none"})
				return
			}
		}
		http.NotFound(w, r)
	})
	return programaccess.DocumentTransport{Dial: site.Dial, RootCAs: site.RootCAs()}
}

// Wire 程序与本系统之间的往来：记下它拿到的凭证与走过的地址
type Wire struct {
	mu sync.Mutex
	// Secrets 令牌、授权码这些不该留在别处的
	secrets map[string]string
	visited []string
	// expireAtOnce 见 ConnectExpiring
	expireAtOnce bool
}

// RoundTrip 照常发出去，顺带记下
func (w *Wire) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.visited = append(w.visited, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, resp.StatusCode))
	if r.URL.Path != programaccess.IssuerPath+"/token" || resp.StatusCode != http.StatusOK {
		return resp, nil
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	for _, key := range []string{"access_token", "refresh_token"} {
		value, _ := body[key].(string)
		w.secrets[fmt.Sprintf("%s #%d", key, len(w.secrets))] = value
		w.secrets["now "+key] = value
	}
	if w.expireAtOnce {
		body["expires_in"] = 1
		raw, _ = json.Marshal(body)
	}
	resp.Body, resp.ContentLength = io.NopCloser(strings.NewReader(string(raw))), int64(len(raw))
	resp.Header.Del("Content-Length")
	return resp, nil
}

// Secrets 程序拿到过的凭证：名字 → 值
func (w *Wire) Secrets() map[string]string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]string{}
	for k, v := range w.secrets {
		out[k] = v
	}
	return out
}

// AccessToken 现在手里的访问令牌
func (w *Wire) AccessToken() string { return w.Secrets()["now access_token"] }

// RefreshToken 现在手里的续期令牌
func (w *Wire) RefreshToken() string { return w.Secrets()["now refresh_token"] }

// Visited 依次走过的地址：「方法 路径 状态码」
func (w *Wire) Visited() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.visited...)
}

// Person 打开授权地址的那个人：在浏览器里登录、点允许，返回浏览器最后被送去的地址（程序的回调地址）
type Person func(authorizeURL string) string

// Connect 程序连上来：没带令牌 → 发现文件 → 授权（person）→ 换令牌 → 连上。返回连上的会话与往来的记录
func Connect(t testing.TB, endpoint string, p Program, person Person) (*mcp.ClientSession, *Wire, error) {
	t.Helper()
	return connect(t, endpoint, p, person, &Wire{secrets: map[string]string{}})
}

// ConnectExpiring 同 Connect，但拿到的令牌一到手就当成过期：开发包每次调用之前都会自己去续
func ConnectExpiring(t testing.TB, endpoint string, p Program, person Person) (*mcp.ClientSession, *Wire, error) {
	t.Helper()
	return connect(t, endpoint, p, person, &Wire{secrets: map[string]string{}, expireAtOnce: true})
}

func connect(t testing.TB, endpoint string, p Program, person Person, wire *Wire) (*mcp.ClientSession, *Wire, error) {
	t.Helper()
	httpClient := &http.Client{Transport: wire, Timeout: 20 * time.Second}
	var landed string // 这个人走完之后浏览器停在哪
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &auth.ClientIDMetadataDocumentConfig{URL: p.ID},
		RedirectURL:                    p.Callback, Client: httpClient,
		AuthorizationCodeFetcher: func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			if landed == "" { // 没连上时开发包会从头再试一次：人只点一次，再来得到的是同一个结果
				landed = cmp.Or(person(args.URL), "nowhere")
			}
			back, err := url.Parse(landed)
			if err != nil || !strings.HasPrefix(back.String(), p.Callback+"?") {
				return nil, fmt.Errorf("没有回到程序的回调地址: %v %w", back, err)
			}
			q := back.Query()
			if reason := q.Get("error"); reason != "" {
				return nil, fmt.Errorf("%s", reason)
			}
			wire.mu.Lock()
			wire.secrets["code"] = q.Get("code")
			wire.mu.Unlock()
			return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "example-assistant", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient, OAuthHandler: handler, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err == nil {
		t.Cleanup(func() { _ = session.Close() })
	}
	return session, wire, err
}
