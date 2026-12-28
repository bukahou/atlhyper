package atlhyper_master_v2

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/gateway"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/agent"
)

// oneCluster 有一个集群在上报：list_clusters 这个工具真的跑得起来
type oneCluster struct{}

func (oneCluster) ListClusters(context.Context) ([]agent.ClusterInfo, error) {
	return []agent.ClusterInfo{{ClusterID: "shop-cluster", Status: "online"}}, nil
}

// newRigMCP 与 master.go 同样的装配，工具目录是真的
func newRigMCP(r *externalLoginRig, svc service.Service) gateway.MCPEntry {
	r.t.Helper()
	registry := toolkit.NewRegistry()
	aitools.Register(registry, aitools.Deps{Clusters: oneCluster{}})
	base, err := toolbase.NewToolBase(registry, r.db.Audit, toolbase.Options{})
	if err != nil {
		r.t.Fatal(err)
	}
	entry, err := newMCPServer(r.config, svc, r.db, r.programs, registry, base)
	if err != nil {
		r.t.Fatal(err)
	}
	return entry
}

func withMCP(c *config.AppConfig) {
	c.MCP = config.MCPConfig{Enabled: true, TrustedPrograms: config.CSVList{programaccesstest.TrustedPrefix}, RateLimitPerMinute: 1000, MaxResultChars: 20000}
}

// programRig 打开了 MCP 入口的主控：ops 是管理员，alice（1 级）用账号密码登录
type programRig struct {
	*externalLoginRig
	ops *webTab
}

func newProgramRig(t *testing.T, configure ...func(*config.AppConfig)) *programRig {
	t.Helper()
	previous := config.GlobalConfig.Server.ClientIPHeader
	config.GlobalConfig.Server.ClientIPHeader = clientIPHeaderForTest // 路由读全局配置
	t.Cleanup(func() { config.GlobalConfig.Server.ClientIPHeader = previous })
	r := &programRig{externalLoginRig: newExternalLoginRig(t, append([]func(*config.AppConfig){withFirstAdmin, withMCP}, configure...)...)}
	r.ops = r.tab()
	r.ops.login("ops", opsPassword).want("管理员登录", 200, "")
	return r
}

func (r *programRig) endpoint() string { return r.base + "/mcp" }

// local 建一个设好口令的本地账号，返回他登录着的浏览器
func (r *programRig) local(name string) (*webTab, int64) {
	r.t.Helper()
	var made created
	r.ops.post("/api/v2/user/register", admin.RegisterRequest{Username: name}).want("建号", 200, "").into(&made)
	tab := r.tab()
	tab.setPassword(made.Data.SetupCode, alicePassword).want("设口令", 200, "")
	return tab, made.Data.UserID
}

// social 用外部账号登录进来，1 级
func (r *programRig) social(who conformance.TestUser) (*webTab, int64) {
	r.t.Helper()
	r.waitAvailable(true)
	tab := r.socialSignIn(who, "/")
	id := r.ops.members()[who.Name+" (google)"].ID
	r.ops.post("/api/v2/user/update-role", map[string]any{"userId": id, "role": 1}).want("给 1 级", 200, "")
	return tab, id
}

// socialSignIn 在上游走一趟回来；回来要去的地址就是出发时的 next
func (r *programRig) socialSignIn(who conformance.TestUser, next string) *webTab {
	r.t.Helper()
	landed := r.newBrowser().signIn(who, next)
	if landed.Get("next") != next {
		r.t.Errorf("登录之后要去 %q，应为 %q", landed.Get("next"), next)
	}
	access, _ := r.me(landed)
	tab := r.tab()
	tab.access, tab.refresh = access, landed.refresh
	return tab
}

type stepAnswer struct{ Data account.ConnectStep }

// open 浏览器打开授权地址，被送去允许页：返回允许页地址里的那一段
func (r *programRig) open(authorizeURL string) string {
	r.t.Helper()
	resp, to := r.newBrowser().get(authorizeURL)
	if resp.StatusCode != http.StatusFound || to == nil || to.Path != "/connect" || to.Query().Get("request") == "" || len(to.Query()) != 1 {
		r.t.Fatalf("授权地址：%d 跳到 %v", resp.StatusCode, to)
	}
	return to.Query().Get("request")
}

// ask 允许页打开：问什么
func (w *webTab) ask(request string) account.ConnectStep {
	w.r.t.Helper()
	var step stepAnswer
	w.post("/api/v2/auth/connect/request", account.ConnectRequest{Request: request}).want("允许页", 200, "").into(&step)
	return step.Data
}

// press 点允许或拒绝
func (w *webTab) press(button string, prompt *account.ConnectPrompt) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/connect/"+button, account.ConnectDecision{Ticket: prompt.Ticket, AccountID: prompt.Account.ID})
}

// allows 登录着的这个人：打开授权地址，问了就点允许
func (w *webTab) allows(r *programRig) programaccesstest.Person {
	return func(authorizeURL string) string {
		step := w.ask(r.open(authorizeURL))
		if step.Prompt == nil {
			return step.RedirectURL
		}
		var decided stepAnswer
		w.press("allow", step.Prompt).want("允许", 200, "").into(&decided)
		return decided.Data.RedirectURL
	}
}

// connection 连着的一个程序
type connection struct {
	r       *programRig
	session *mcp.ClientSession
	wire    *programaccesstest.Wire
}

func (r *programRig) connect(tab *webTab, p programaccesstest.Program) *connection {
	r.t.Helper()
	session, wire, err := programaccesstest.Connect(r.t, r.endpoint(), p, tab.allows(r))
	if err != nil {
		r.t.Fatalf("%s 连不上：%v；走过 %v", p.ID, err, wire.Visited())
	}
	return &connection{r, session, wire}
}

func (c *connection) tools() []string {
	c.r.t.Helper()
	listed, err := c.session.ListTools(c.r.t.Context(), nil)
	if err != nil {
		c.r.t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// status 拿着现在这张访问令牌直接问一次，返回状态码与质询
func (c *connection) status() (int, string) {
	return c.r.callMCP(c.wire.AccessToken())
}

func (r *externalLoginRig) callMCP(token string) (int, string) {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, r.base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_clusters","arguments":{}}}`))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK && !strings.Contains(string(body), "shop-cluster") {
		r.t.Errorf("工具没有真的跑：%s", body)
	}
	return resp.StatusCode, resp.Header.Get("WWW-Authenticate")
}

// renew 拿现在这张续期令牌直接去续，返回状态码与错误
func (c *connection) renew(p programaccesstest.Program) (int, string) {
	c.r.t.Helper()
	resp, err := http.PostForm(c.r.base+"/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {p.ID}, "refresh_token": {c.wire.RefreshToken()}, "resource": {c.r.endpoint()}})
	if err != nil {
		c.r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body.Error
}

func (c *connection) wantAlive(when string) {
	c.r.t.Helper()
	if status, _ := c.status(); status != http.StatusOK {
		c.r.t.Errorf("%s：应当照常能用，得到 %d", when, status)
	}
}

// wantCut 断开了：下一次调用就被拒，续期也续不了
func (c *connection) wantCut(when string, p programaccesstest.Program) {
	c.r.t.Helper()
	if status, challenge := c.status(); status != http.StatusUnauthorized || !strings.Contains(challenge, `error="invalid_token"`) {
		c.r.t.Errorf("%s：下一次调用应当 401 invalid_token，得到 %d %q", when, status, challenge)
	}
	if status, reason := c.renew(p); status != http.StatusBadRequest || reason != "invalid_grant" {
		c.r.t.Errorf("%s：续期应当 invalid_grant，得到 %d %s", when, status, reason)
	}
}

func (w *webTab) programs() account.ProgramsView {
	w.r.t.Helper()
	var body struct{ Data account.ProgramsView }
	w.send(http.MethodGet, "/api/v2/auth/account/programs", "").want("已连接的程序", 200, "").into(&body)
	return body.Data
}

// audited 审计里某个动作的记录：谁、对哪个程序、成没成
func (r *programRig) audited(action string, atLeast int) []string {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var found []string
		for _, entry := range r.audits(1) {
			if entry.Action == action && entry.Resource == "program" {
				result := "没成 " + entry.ErrorMessage
				if entry.Success {
					result = "成了"
				}
				target := ""
				if entry.Target != nil {
					target = entry.Target.Name
				}
				found = append(found, entry.Username+"→"+target+" "+result)
			}
		}
		if len(found) >= atLeast || time.Now().After(deadline) {
			slices.Sort(found)
			return found
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// challengeOf PKCE 的 S256
func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
