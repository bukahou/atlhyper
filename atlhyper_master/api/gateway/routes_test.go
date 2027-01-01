package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	accountHandler "AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/intake/agentquery/agentquerytest"
	"AtlHyper/atlhyper_master/investigate/ai"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

// 只实现主体解析需要的方法；受限路由在权限检查处就被拦下，不会走到 handler。
type stubRouterSvc struct {
	service.Service
	users          map[int64]*database.User
	tokenIssuedFor []string // 记录签发令牌时收到的集群 ID
	// authenticatedAt 这些用户的登录是什么时候认证的（要「先确认是本人」的接口看它）；零值 = 不知道
	authenticatedAt time.Time

	apiTokenIssuedFor []int64 // 记录签发访问令牌时收到的服务账号 id
	apiTokenIssuedBy  string

	logs *agentquerytest.Station // 日志查询发给它
	// run 不为 nil 时指令都交给它（读 Secret 与 ConfigMap 内容的测试接真的指令服务）
	run func(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error)

	programsAsked int // 问过几次事件开始那会儿谁在用
}

func (s *stubRouterSvc) IssueClusterToken(_ context.Context, clusterID string) (*model.ClusterTokenIssued, error) {
	s.tokenIssuedFor = append(s.tokenIssuedFor, clusterID)
	return &model.ClusterTokenIssued{Token: "atlk_placeholder-not-a-real-token", TokenPrefix: "atlk_pla"}, nil
}

func (s *stubRouterSvc) IssueAPIToken(_ context.Context, _ model.Operator, accountID int64, _ *model.IssueAPITokenRequest, issuedBy string) (*model.APITokenIssued, error) {
	s.apiTokenIssuedFor = append(s.apiTokenIssuedFor, accountID)
	s.apiTokenIssuedBy = issuedBy
	return &model.APITokenIssued{Token: "atlp_placeholder-not-a-real-token", TokenPrefix: "atlp_pla"}, nil
}

func (s *stubRouterSvc) GetUserByID(_ context.Context, id int64) (*database.User, error) {
	return s.users[id], nil
}

type stubAudit struct{ database.AuditRepository }

func (stubAudit) Create(context.Context, *database.AuditLog) error { return nil }

// recordingAudit 把写入的审计记录送进 channel（审计中间件是异步写的）
type recordingAudit struct {
	database.AuditRepository
	records chan *database.AuditLog
}

func (a *recordingAudit) Create(_ context.Context, entry *database.AuditLog) error {
	a.records <- entry
	return nil
}

func (a *recordingAudit) wait(t *testing.T) *database.AuditLog {
	t.Helper()
	select {
	case entry := <-a.records:
		return entry
	case <-time.After(2 * time.Second):
		t.Fatal("没有写审计")
		return nil
	}
}

// stubSessions 访问令牌「test-access-<id>」认作替身里的那个用户（令牌的签发与核对在 auth/session 里测）；
// 建会话、刷新、退出在这些路由测试里用不到
type stubSessions struct {
	accountHandler.SessionAPI
	svc *stubRouterSvc
}

func (s stubSessions) VerifyAccessToken(_ context.Context, token string) (*session.Login, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(token, "test-access-"), 10, 64)
	if err != nil || s.svc.users[id] == nil {
		return nil, session.ErrInvalidToken
	}
	return &session.Login{User: s.svc.users[id], SessionID: "test-session-" + strconv.FormatInt(id, 10), AuthenticatedAt: s.svc.authenticatedAt}, nil
}

// testBearer 替身用户 id 的 Authorization 头
func testBearer(userID int64) string { return "Bearer test-access-" + strconv.FormatInt(userID, 10) }

type stubAI struct{ ai.AIService }
type stubGitHub struct{ github.Client }

func testRouter(t *testing.T) http.Handler {
	t.Helper()
	_, h := testRouterWithSpecs(t)
	return h
}

// testRouterWithSpecs 同 testRouter，另返回 Router 本身，供遍历已注册的路由声明
func testRouterWithSpecs(t *testing.T) (*Router, http.Handler) {
	t.Helper()
	r, h, _ := testRouterWithStub(t)
	return r, h
}

// testRouterWithStub 同 testRouterWithSpecs，另返回 service 替身，供核对 handler 收到的参数。
// 按模块条件注册的几组全部打开（AI 对话、GitHub、外部身份登录），与 FullRouteTable 注册同一批路由，
// 遍历全部路由的守卫才看得到它们；外部登录的处理函数是空模块，⛔ 别在这里真的调用它的两个地址
func testRouterWithStub(t *testing.T) (*Router, http.Handler, *stubRouterSvc) {
	t.Helper()
	svc := &stubRouterSvc{users: map[int64]*database.User{
		1: {ID: 1, Username: "member", Role: middleware.RoleMember, Status: 1},
		2: {ID: 2, Username: "viewer", Role: middleware.RoleViewer, Status: 1},
		3: {ID: 3, Username: "operator", Role: middleware.RoleOperator, Status: 1},
		4: {ID: 4, Username: "admin", Role: middleware.RoleAdmin, Status: 1},
	}}
	r := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc})
	r.SetExternalLogin(&externallogin.ExternalLogin{})
	r.SetPrograms(programsOff{}, nil)
	return r, r.Handler(), svc
}

// probePath 把注册路径换成能命中它的具体请求路径（子树模式 "/x/" 补一段）
func probePath(path string) string {
	if strings.HasSuffix(path, "/") {
		return path + "probe"
	}
	return path
}

func call(t *testing.T, h http.Handler, method, path string, userID int64) int {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if userID > 0 {
		req.Header.Set("Authorization", testBearer(userID))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// 内容级 / 凭据 / 写操作 / 配置接口：访客 401，成员 403（成员与访客权限相同，只是已识别身份）。
func TestRoutes_LevelZeroCannotReachSensitive(t *testing.T) {
	h := testRouter(t)
	sensitive := []struct{ method, path string }{
		{"POST", "/api/v2/observe/logs/query"},
		{"GET", "/api/v2/observe/traces"},
		{"GET", "/api/v2/observe/traces/abc"},
		{"GET", "/api/v2/observe/traces/correlations"},
		// 接入体检的立刻重查会让 Agent 现查 ClickHouse：要能看链路（1 级），访客不能放大查询
		{"POST", "/api/v2/observe/services/shop/gateway/conformance/recheck"},
		{"GET", "/api/v2/commands/history"},
		{"GET", "/api/v2/commands/abc"},
		{"GET", "/api/v2/ai/conversations"},
		{"POST", "/api/v2/ai/chat"},
		{"GET", "/api/github/connection"},
		{"GET", "/api/v2/secrets"},
		{"GET", "/api/v2/secrets/detail"},
		{"POST", "/api/v2/ops/secrets/data"},
		{"POST", "/api/v2/ops/pods/logs"},
		{"GET", "/api/v2/audit/logs"},
		{"GET", "/api/v2/ai/providers"},
		{"GET", "/api/v2/user/list"},
		{"POST", "/api/v2/user/update-role"},
		{"GET", "/api/v2/admin/clusters"},
		{"POST", "/api/v2/admin/clusters"},
		{"PUT", "/api/v2/admin/clusters/c1"},
		{"POST", "/api/v2/admin/clusters/c1/token"},
		{"DELETE", "/api/v2/admin/clusters/c1"},
		{"GET", "/api/v2/admin/clusters/c1/entry-path"},
		{"POST", "/api/v2/admin/clusters/c1/entry-path/components"},
		{"DELETE", "/api/v2/admin/clusters/c1/entry-path/components/3"},
		{"GET", "/api/v2/admin/service-accounts"},
		{"POST", "/api/v2/admin/service-accounts"},
		{"PUT", "/api/v2/admin/service-accounts/7"},
		{"DELETE", "/api/v2/admin/service-accounts/7"},
		{"POST", "/api/v2/admin/service-accounts/7/tokens"},
		{"DELETE", "/api/v2/admin/service-accounts/7/tokens/3"},
	}
	for _, c := range sensitive {
		if got := call(t, h, c.method, c.path, 0); got != http.StatusUnauthorized {
			t.Errorf("访客 %s %s = %d, want 401", c.method, c.path, got)
		}
		if got := call(t, h, c.method, c.path, 1); got != http.StatusForbidden {
			t.Errorf("成员 %s %s = %d, want 403", c.method, c.path, got)
		}
	}
}

// 分档边界：Viewer 读不到凭据、做不了操作；Operator 管不了用户。
func TestRoutes_LevelBoundaries(t *testing.T) {
	h := testRouter(t)
	cases := []struct {
		method, path string
		userID       int64
		want         int
	}{
		{"GET", "/api/v2/secrets", 2, http.StatusForbidden},
		{"POST", "/api/v2/ops/deployments/scale", 2, http.StatusForbidden},
		{"GET", "/api/v2/user/list", 3, http.StatusForbidden},
		{"PUT", "/api/v2/ai/providers/1", 3, http.StatusForbidden},
		// 集群注册表与令牌签发只给 Admin：Operator 看不到列表，也签发不了令牌
		{"GET", "/api/v2/admin/clusters", 3, http.StatusForbidden},
		{"POST", "/api/v2/admin/clusters/c1/token", 3, http.StatusForbidden},
		{"DELETE", "/api/v2/admin/clusters/c1", 3, http.StatusForbidden},
		// 入口路径与集群注册表同一权限：Operator 看不到、也改不了
		{"GET", "/api/v2/admin/clusters/c1/entry-path", 3, http.StatusForbidden},
		{"POST", "/api/v2/admin/clusters/c1/entry-path/components", 3, http.StatusForbidden},
		{"DELETE", "/api/v2/admin/clusters/c1/entry-path/components/3", 3, http.StatusForbidden},
		// 服务账号与访问令牌和用户管理同一权限：Operator 看不到、也签发不了
		{"GET", "/api/v2/admin/service-accounts", 3, http.StatusForbidden},
		{"POST", "/api/v2/admin/service-accounts/7/tokens", 3, http.StatusForbidden},
		{"DELETE", "/api/v2/admin/service-accounts/7/tokens/3", 3, http.StatusForbidden},
	}
	for _, c := range cases {
		if got := call(t, h, c.method, c.path, c.userID); got != c.want {
			t.Errorf("user %d %s %s = %d, want %d", c.userID, c.method, c.path, got, c.want)
		}
	}
}

// 中间件的状态与机器的状态一样，谁都能看（没有写集群的请求过了权限才会得到 400）
func TestRoutes_MiddlewareIsClusterShape(t *testing.T) {
	h := testRouter(t)
	for userID := range int64(5) {
		if got := call(t, h, http.MethodGet, "/api/v2/observe/middleware", userID); got != http.StatusBadRequest {
			t.Errorf("用户 %d = %d", userID, got)
		}
	}
}

// 同一路径上，写方法按自己声明的权限把关，不继承读方法的权限。
func TestRoutes_WritePermissionIndependentOfRead(t *testing.T) {
	h := testRouter(t)
	cases := []struct {
		method, path string
		userID       int64
		want         int
	}{
		{"PUT", "/api/v2/slo/targets", 0, http.StatusUnauthorized}, // 访客能看 SLO，不能改目标
		{"PUT", "/api/v2/slo/targets", 2, http.StatusForbidden},    // Viewer 也不能
		{"PUT", "/api/v2/slo/targets", 3, http.StatusBadRequest},   // Operator 过了权限，空请求体被校验拦下
		{"POST", "/api/v2/ai/providers", 3, http.StatusForbidden},  // Operator 能看 AI 配置，不能新建
	}
	for _, c := range cases {
		if got := call(t, h, c.method, c.path, c.userID); got != c.want {
			t.Errorf("user %d %s %s = %d, want %d", c.userID, c.method, c.path, got, c.want)
		}
	}
}

// SLO 目标只剩写：页面从 SLO 入口列表里每个域名自带的目标取值，没有单独读目标的接口（GET 由 ServeMux 405）
func TestRoutes_SLOTargetsWriteOnly(t *testing.T) {
	r, h := testRouterWithSpecs(t)
	for _, s := range r.specs {
		if s.path == "/api/v2/slo/targets" && s.method != http.MethodPut {
			t.Errorf("不应登记 %s %s", s.method, s.path)
		}
	}
	for _, userID := range []int64{0, 4} {
		if got := call(t, h, http.MethodGet, "/api/v2/slo/targets?cluster_id=c1", userID); got != http.StatusMethodNotAllowed {
			t.Errorf("user %d GET /api/v2/slo/targets = %d, want 405", userID, got)
		}
	}
}

// 路由按（方法，路径）注册：没声明的方法由 ServeMux 直接 405（带 Allow 头），到不了 handler。
// 例外有两种，落到的都仍是一条已声明（自带权限检查）的路由：
//  1. ServeMux 的子树补斜杠重定向：/x 没声明该方法、而 /x/ 声明了，就 307 到 /x/
//  2. 固定路径与同级的通配路径并存（/rules/order 与 /rules/{id}）：固定路径没声明的方法，
//     由通配路径接走，路径的最后一段被当成 id（见 wildcardSiblingDeclares）
//
// 用 Admin 请求，排除权限的干扰。
func TestRoutes_UndeclaredMethodRejected(t *testing.T) {
	r, h := testRouterWithSpecs(t)
	if len(r.specs) == 0 {
		t.Fatal("没有登记任何路由声明")
	}
	declared := map[string]map[string]bool{}
	for _, s := range r.specs {
		if declared[s.path] == nil {
			declared[s.path] = map[string]bool{}
		}
		declared[s.path][s.method] = true
	}
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	for path, allowed := range declared {
		for _, m := range methods {
			if allowed[m] {
				continue
			}
			req := httptest.NewRequest(m, probePath(path), nil)
			req.Header.Set("Authorization", testBearer(4))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			redirect := rec.Code == http.StatusTemporaryRedirect || rec.Code == http.StatusPermanentRedirect
			if redirect && declared[path+"/"][m] && rec.Header().Get("Location") == path+"/" {
				continue
			}
			if wildcardSiblingDeclares(declared, path, m) && rec.Code != http.StatusOK {
				continue
			}
			if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") == "" {
				t.Errorf("%s %s = %d (Allow=%q), want 405 由 ServeMux 拒绝", m, path, rec.Code, rec.Header().Get("Allow"))
			}
		}
	}
}

// wildcardSiblingDeclares 与 path 同级、最后一段是通配符的路径（如 /rules/{id} 之于 /rules/order）是否声明了该方法。
// 是的话，这个方法的请求会被那条通配路由接走，而不是 405
func wildcardSiblingDeclares(declared map[string]map[string]bool, path, method string) bool {
	parent := path[:strings.LastIndex(path, "/")+1]
	if strings.HasSuffix(path, "}") {
		return false // path 自己就是通配路径
	}
	for candidate, methods := range declared {
		lastSegment := strings.TrimPrefix(candidate, parent)
		if strings.HasPrefix(candidate, parent) && strings.HasPrefix(lastSegment, "{") && strings.HasSuffix(lastSegment, "}") && methods[method] {
			return true
		}
	}
	return false
}

// 访客能用的写方法只有登录类入口；挂了权限的写方法不得是 0 级权限，访客一律 401。
func TestRoutes_GuestCannotWrite(t *testing.T) {
	r, h := testRouterWithSpecs(t)
	openWrites := map[string]bool{
		"POST /api/v2/user/login":           true,
		"POST /api/v2/auth/session/refresh": true, // 凭 Cookie 里的刷新令牌，另有防跨站的请求头
		"POST /api/v2/auth/session/logout":  true,
		"POST /api/v2/auth/setup":           true, // 凭管理员转交的注册链接设密码
		"POST /api/v2/auth/password/start":  true, // 往名单里的邮箱寄验证码
		"POST /api/v2/auth/password/finish": true, // 凭寄到邮箱的验证码设密码
	}
	signedIn := 0
	for _, s := range r.specs {
		if s.method == http.MethodGet {
			continue
		}
		key := s.method + " " + s.path
		if s.signedIn { // 只碰本人自己的账号：不看等级，但一定要登录
			signedIn++
			if got := call(t, h, s.method, s.path, 0); got != http.StatusUnauthorized {
				t.Errorf("访客 %s = %d, want 401", key, got)
			}
			continue
		}
		if s.perm == "" {
			if !openWrites[key] {
				t.Errorf("无需主体的写方法不在白名单里: %s", key)
			}
			continue
		}
		if middleware.Allowed(middleware.RoleMember, s.perm) {
			t.Errorf("写方法挂了 0 级权限: %s (%s)", key, s.perm)
		}
		if got := call(t, h, s.method, probePath(s.path), 0); got != http.StatusUnauthorized {
			t.Errorf("访客 %s = %d, want 401", key, got)
		}
	}
	if signedIn != 13 {
		t.Errorf("要登录、不看等级的写接口有 %d 个：只该是改自己的密码（要验证码、改）、名字，补邮箱（两步），确认是本人、退出别处的登录，总览那条提醒「先不管」，与自己的外部程序（问什么、允许、拒绝、断开一个、断开全部）", signedIn)
	}
}

// AI 工具按网关权限名授权（ai 包不引用网关包，只用字符串）：名字必须都在权限表里，改名时这里会失败。
func TestAIToolPermissionsAreGatewayPermissions(t *testing.T) {
	known := map[string]bool{}
	for _, g := range middleware.PermissionTable() {
		known[string(g.Permission)] = true
	}
	for _, p := range aitools.PermissionNames() {
		if !known[p] {
			t.Errorf("AI 工具用到的权限 %q 不在网关权限表里", p)
		}
	}
}

// 2 级及以上（凭据与写操作）的非 GET 路由一律审计。
func TestRoutes_PrivilegedNonGetAudited(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	minLevel := map[middleware.Permission]int{}
	for _, g := range middleware.PermissionTable() {
		minLevel[g.Permission] = g.MinLevel
	}
	for _, s := range r.specs {
		// 交口令、设定码、允许凭证的：一律审计，而且不记请求体。允许页「问什么」不改动什么，不审计
		if key := s.method + " " + s.path; (s.signedIn && s.method != http.MethodGet && key != "POST /api/v2/auth/connect/request" || key == "POST /api/v2/user/login" || key == "POST /api/v2/auth/setup" || key == "POST /api/v2/auth/password/finish") && (!s.audited || !s.credentials) {
			t.Errorf("要审计、不记请求体: %s", key)
		}
		if s.method == http.MethodGet || s.perm == "" {
			continue
		}
		if minLevel[s.perm] >= middleware.RoleOperator && !s.audited {
			t.Errorf("未审计: %s %s (%s)", s.method, s.path, s.perm)
		}
	}
}

// 无需主体的路由不受 token 状态影响：过期 / 无效 token 也能登录。
func TestRoutes_OpenRoutesIgnoreBadToken(t *testing.T) {
	h := testRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Authorization", "Bearer expired.or.bad")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("/health = %d", rec.Code)
	}
}

// 未启用外部登录：providers 返回空列表，start / callback 不存在；以前的两个地址也没有了
// （testRouter 打开了外部登录，这里另建一个不设的）
func TestRoutes_ExternalLoginDisabled(t *testing.T) {
	_, _, svc := testRouterWithStub(t)
	h := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc}).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/providers", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"data":[]`) {
		t.Errorf("providers = %d %s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/api/v2/auth/federation/sso/start", "/api/v2/auth/federation/sso/callback", "/api/v2/auth/oidc/start", "/api/v2/auth/oidc/callback"} {
		if got := call(t, h, http.MethodGet, p, 0); got != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, got)
		}
	}
}

// 整份快照不经任何接口对外返回：资源各走自己的列表 / 详情接口，由各接口按权限裁剪字段。
func TestRoutes_NoWholeSnapshotEndpoint(t *testing.T) {
	r, h := testRouterWithSpecs(t)
	for _, userID := range []int64{0, 1, 2, 3, 4} {
		if code := call(t, h, http.MethodGet, "/api/v2/clusters/c1", userID); code != http.StatusNotFound {
			t.Errorf("GET /api/v2/clusters/c1 (user %d) = %d, want 404", userID, code)
		}
	}
	// 集群列表不受影响
	listDeclared := false
	for _, s := range r.specs {
		if s.method == http.MethodGet && s.path == "/api/v2/clusters" {
			listDeclared = true
		}
	}
	if !listDeclared {
		t.Error("GET /api/v2/clusters 未登记")
	}
}

// 集群注册表的五个接口都已登记，全部要求 clusters.manage，写方法一律审计。
func TestRoutes_ClusterRegistryDeclared(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	want := map[string]bool{ // 方法 路径 → 是否审计
		"GET /api/v2/admin/clusters":                    false,
		"POST /api/v2/admin/clusters":                   true,
		"PUT /api/v2/admin/clusters/{clusterId}":        true,
		"POST /api/v2/admin/clusters/{clusterId}/token": true,
		"DELETE /api/v2/admin/clusters/{clusterId}":     true,
		// 入口路径：看与改都与集群注册表同一权限，写方法审计
		"GET /api/v2/admin/clusters/{clusterId}/entry-path":                    false,
		"POST /api/v2/admin/clusters/{clusterId}/entry-path/components":        true,
		"DELETE /api/v2/admin/clusters/{clusterId}/entry-path/components/{id}": true,
	}
	found := map[string]bool{}
	for _, s := range r.specs {
		key := s.method + " " + s.path
		audited, expected := want[key]
		if !expected {
			continue
		}
		found[key] = true
		if s.perm != middleware.PermClustersManage {
			t.Errorf("%s 的权限 = %q, want clusters.manage", key, s.perm)
		}
		if s.audited != audited {
			t.Errorf("%s 的审计 = %v, want %v", key, s.audited, audited)
		}
	}
	for key := range want {
		if !found[key] {
			t.Errorf("路由未登记: %s", key)
		}
	}
}

// 路径里的集群 ID 穿过审计与权限两层包装后原样到达 handler（含带点的 ID）。
func TestRoutes_ClusterRegistryPathParamReachesHandler(t *testing.T) {
	_, h, svc := testRouterWithStub(t)
	for _, clusterID := range []string{"prod-1", "prod.tokyo"} {
		if got := call(t, h, http.MethodPost, "/api/v2/admin/clusters/"+clusterID+"/token", 4); got != http.StatusOK {
			t.Fatalf("Admin 签发 %s 的令牌 = %d, want 200", clusterID, got)
		}
	}
	if len(svc.tokenIssuedFor) != 2 || svc.tokenIssuedFor[0] != "prod-1" || svc.tokenIssuedFor[1] != "prod.tokyo" {
		t.Errorf("handler 收到的集群 ID = %v", svc.tokenIssuedFor)
	}
}

// 服务账号的六个接口都已登记，全部要求 user.manage（不另设权限），写方法一律审计。
func TestRoutes_ServiceAccountsDeclared(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	want := map[string]bool{ // 方法 路径 → 是否审计
		"GET /api/v2/admin/service-accounts":                          false,
		"POST /api/v2/admin/service-accounts":                         true,
		"PUT /api/v2/admin/service-accounts/{id}":                     true,
		"DELETE /api/v2/admin/service-accounts/{id}":                  true,
		"POST /api/v2/admin/service-accounts/{id}/tokens":             true,
		"DELETE /api/v2/admin/service-accounts/{id}/tokens/{tokenId}": true,
	}
	found := map[string]bool{}
	for _, s := range r.specs {
		key := s.method + " " + s.path
		audited, expected := want[key]
		if !expected {
			continue
		}
		found[key] = true
		if s.perm != middleware.PermUserManage {
			t.Errorf("%s 的权限 = %q, want user.manage", key, s.perm)
		}
		if s.audited != audited {
			t.Errorf("%s 的审计 = %v, want %v", key, s.audited, audited)
		}
	}
	for key := range want {
		if !found[key] {
			t.Errorf("路由未登记: %s", key)
		}
	}
}

// 签发访问令牌：路径里的账号 id 与当前管理员的用户名穿过审计与权限两层包装后到达 handler；
// 审计记下的只有请求体与状态码，响应里的明文不进审计
func TestRoutes_IssueAPITokenThroughAuditAndPermission(t *testing.T) {
	_, _, svc := testRouterWithStub(t) // 设好测试用的用户
	audit := &recordingAudit{records: make(chan *database.AuditLog, 1)}
	h := NewRouter(svc, &database.DB{Audit: audit}, stubAI{}, nil, stubGitHub{}, stubSessions{svc: svc}).Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/v2/admin/service-accounts/7/tokens", strings.NewReader(`{"name":"prod"}`))
	req.Header.Set("Authorization", testBearer(4))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "atlp_placeholder-not-a-real-token") {
		t.Fatalf("Admin 签发 = %d：%s", rec.Code, rec.Body)
	}
	if len(svc.apiTokenIssuedFor) != 1 || svc.apiTokenIssuedFor[0] != 7 || svc.apiTokenIssuedBy != "admin" {
		t.Errorf("handler 收到的账号 id = %v，签发人 = %q", svc.apiTokenIssuedFor, svc.apiTokenIssuedBy)
	}
	entry := audit.wait(t)
	if entry.Action != "create" || entry.Resource != "api_token" || entry.Path != "/api/v2/admin/service-accounts/7/tokens" ||
		entry.StatusCode != http.StatusCreated {
		t.Errorf("审计记录不对：%+v", entry)
	}
	if strings.Contains(entry.RequestBody+entry.ErrorMessage, "atlp_") {
		t.Errorf("审计里不应出现令牌明文：%+v", entry)
	}
}

// 服务账号的等级上限（model）与网关的角色等级一致：上限是 Operator，服务账号拿不到系统配置权限
func TestServiceAccountMaxRoleIsOperator(t *testing.T) {
	if model.ServiceAccountMaxRole != middleware.RoleOperator {
		t.Errorf("model.ServiceAccountMaxRole = %d, want RoleOperator(%d)", model.ServiceAccountMaxRole, middleware.RoleOperator)
	}
	if middleware.Allowed(model.ServiceAccountMaxRole, middleware.PermUserManage) {
		t.Error("服务账号的最高等级不应拿到 user.manage")
	}
}

// 没有通用的「下发任意指令」接口：每个操作走自己的专用接口、按动作声明权限。
// 管理员 POST /api/v2/commands 也落不到任何处理函数上。
func TestRoutes_NoGenericCommandEndpoint(t *testing.T) {
	h := testRouter(t)
	for _, path := range []string{"/api/v2/commands", "/api/v2/commands/"} {
		got := call(t, h, "POST", path, 4)
		if got != http.StatusNotFound && got != http.StatusMethodNotAllowed {
			t.Errorf("管理员 POST %s = %d, want 404 或 405", path, got)
		}
	}
}

// 没有部署接口：/api/deploy/* 不登记任何路由，管理员请求也落不到处理函数上（GitHub 连接接口照常登记）。
func TestRoutes_NoDeployEndpoints(t *testing.T) {
	r, h := testRouterWithSpecs(t)
	githubDeclared := false
	for _, s := range r.specs {
		if strings.HasPrefix(s.path, "/api/deploy") {
			t.Errorf("不应登记 %s %s", s.method, s.path)
		}
		if s.path == "/api/github/connection" {
			githubDeclared = true
		}
	}
	if !githubDeclared {
		t.Error("GET /api/github/connection 未登记")
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/deploy/history"},
		{"PUT", "/api/deploy/config"},
		{"POST", "/api/deploy/sync"},
	} {
		if got := call(t, h, c.method, c.path, 4); got != http.StatusNotFound {
			t.Errorf("管理员 %s %s = %d, want 404", c.method, c.path, got)
		}
	}
}
