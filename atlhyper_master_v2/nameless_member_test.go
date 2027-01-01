package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/apitoken"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/mcpserver"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/gateway"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/atlhyper_master_v2/service/query"
)

// signedIn 令牌就是编号的登录：页面的接口照真的走一遍路由与权限
type signedIn struct {
	gateway.Sessions
	users database.UserRepository
}

func (s signedIn) VerifyAccessToken(ctx context.Context, token string) (*session.Login, error) {
	var id int64
	_, _ = fmt.Sscan(token, &id)
	u, err := s.users.GetByID(ctx, id)
	if err != nil || u == nil {
		return nil, session.ErrInvalidToken
	}
	return &session.Login{User: u, SessionID: token, AuthenticatedAt: time.Now()}, nil
}

// noPrograms 没有成员的外部程序；robot 一个服务账号
type noPrograms struct{}

func (noPrograms) Protect(http.Handler, int64) http.Handler { return http.NotFoundHandler() }
func (noPrograms) CallerFrom(context.Context) (*programaccess.Caller, error) {
	return nil, programaccess.ErrNoCaller
}

type robot struct{}

func (robot) Authenticate(context.Context, string) (apitoken.Caller, error) {
	return apitoken.Caller{UserID: 90, TokenID: 1, Username: "ci-bot", Level: 2}, nil
}

// outlets 页面与外部程序的两扇门，接在正在放的这个主控上
type outlets struct {
	t     *testing.T
	pages http.Handler
	mcp   http.Handler
}

func (p *detectionPlay) outlets(t *testing.T) *outlets {
	q := query.NewQueryService(query.QueryServiceDeps{ChangeEventRepo: p.db.ChangeEvents, WatchStart: p.db.ClusterWatch, ActionPlanRepo: p.db.ActionPlans, IncidentOwnerRepo: p.db.IncidentOwners,
		PostmortemRepo: p.db.Postmortems, DeliveryRepo: p.db.NotifyDelivery, Store: p.store, Bus: p.bus, EventRepo: p.db.Event, SLORepo: p.db.SLO, AIOpsEngine: p.engine, AIOpsAI: p.enricher,
		AdminRepos: query.AdminRepos{Audit: p.db.Audit, Command: p.db.Command, AIReport: p.db.AIReport, AIBudget: p.db.AIRoleBudget}, UserRepo: p.db.User})
	svc := service.NewService(q, nil, nil, nil, nil, nil, nil, nil, nil)
	flow := incidentflow.NewIncidentFlow(p.db.IncidentOwners, p.db.AIOpsIncident, p.db.User, func(role int) bool { return middleware.Allowed(role, middleware.PermIncidentManage) })
	flow.SubscribeActivity(p.notify.OnIncidentActivity)

	router := gateway.NewRouter(svc, p.db, nil, p.enricher, nil, signedIn{users: p.db.User})
	router.SetPlanner(p.planner)
	router.SetIncidentFlow(flow)
	router.SetPostmortems(p.postmortem)
	router.SetNewUsuals(p.engine)

	registry := toolkit.NewRegistry()
	aitools.Register(registry, aitools.Deps{Clusters: svc, Overview: svc, ToolTimeout: time.Second, AIOps: p.engine, Snapshots: p.store, Events: p.db.Event, Changes: svc, Chains: svc, SLORoutes: svc,
		SLOView: svc, Nodes: svc, Services: svc, Incidents: svc, IncidentsOverview: svc, Plans: p.planner})
	base, err := toolbase.NewToolBase(registry, p.db.Audit, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := mcpserver.NewServer(mcpserver.Config{Tools: registry, Base: base, Authenticator: robot{}, Programs: noPrograms{}, Clusters: svc, Audit: p.db.Audit, Levels: middleware.RoleLevels(),
		Allowed: func(level int, permission string) bool {
			return middleware.Allowed(level, middleware.Permission(permission))
		}, RateLimitPerMinute: 1000, MaxResultRunes: 200000, CallTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return &outlets{t: t, pages: router.Handler(), mcp: entry.Handler()}
}

// page 登录着的 who 在页面上做一步，返回响应的全文
func (o *outlets) page(who int64, method, path string, body any) string {
	o.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %d", who))
	rec := httptest.NewRecorder()
	o.pages.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		o.t.Errorf("%s %s：%d %s", method, path, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// tool 外部程序经 MCP 调一个工具，返回交出去的全文
func (o *outlets) tool(name string, args map[string]any) string {
	o.t.Helper()
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(raw)))
	req.Header.Set("Authorization", "Bearer "+"atlp_placeholder-not-real")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	o.mcp.ServeHTTP(rec, req)
	out, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || strings.Contains(string(out), `"isError":true`) || strings.Contains(string(out), `"error":`) && !strings.Contains(string(out), `"result"`) {
		o.t.Errorf("%s：%d %s", name, rec.Code, out)
	}
	return string(out)
}

// 没有名字也没有账号名的成员接手、转交、批准方案、补充说明重新调查：交给模型、外部程序与通知的全文里没有他的邮箱，只有编号；
// 网页上仍是邮箱
func TestNamelessMember_EmailStaysOnThePages(t *testing.T) {
	if withoutRace.Rerun(t, "TestNamelessMember_EmailStaysOnThePages") {
		return
	}
	const alice, bob = int64(41), int64(42)
	emails := map[int64]string{alice: "alice.placeholder@example.com", bob: "bob.placeholder@example.com"}
	const subject = "shop/deployment/orders"
	outside, pages := map[string]string{}, map[string]string{}
	playDetection(t, detectionScenario{name: "没有名字的成员处理一起事件", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		ctx := context.Background()
		for id, email := range emails {
			_, err := p.db.Conn.ExecContext(ctx, `INSERT INTO users (id, kind, email, email_verified, password_hash, role, status, registered_at, created_at, updated_at) VALUES (?, 'local', ?, 1, '', 3, 1, ?, ?, ?)`,
				id, email, "1999-12-01T00:00:00Z", "1999-12-01T00:00:00Z", "1999-12-01T00:00:00Z")
			p.must(err)
		}
		p.must(p.db.AIAutonomy.SaveWithTriggerMode(ctx, &database.AIAutonomy{ProposePlans: true, AllowlistJSON: "[]", UpdatedAt: time.Now().UTC(), UpdatedBy: "ops"}, "", ""))
		p.script[subject] = flowInvestigation{takes: 20 * time.Second, changes: []string{`{"kind":"restart","target":{"kind":"Deployment","namespace":"shop","name":"orders"}}`}}
		out := p.outlets(t)
		p.losesAll("orders", p.broke)
		p.live(15 * time.Minute)

		d := p.openOne(t, subject)
		if d == nil {
			return
		}
		incident := "/api/v2/aiops/incidents/" + d.ID
		pages["接手的回答"] = out.page(alice, http.MethodPost, incident+"/claim", map[string]any{"ownerVersion": 0})
		p.live(time.Minute)
		pages["转交的回答"] = out.page(alice, http.MethodPost, incident+"/handoff", map[string]any{"toUserId": bob, "note": "我要出门", "ownerVersion": 1})
		p.live(time.Minute)
		plans, err := p.planner.ListPlans(ctx, "east", d.ID, 0)
		p.must(err)
		if len(plans.Plans) == 0 {
			t.Error("没有方案可批准")
			return
		}
		pages["批准的回答"] = out.page(bob, http.MethodPost, "/api/v2/plans/"+plans.Plans[0].ID+"/approve", nil)
		p.live(time.Minute)
		out.page(alice, http.MethodPost, "/api/v2/aiops/ai/analyze", map[string]any{"incidentId": d.ID, "note": "昨天改过探测的路径"})
		p.live(5 * time.Minute)

		pages["事件详情"] = out.page(alice, http.MethodGet, incident, nil)
		pages["事件列表"] = out.page(alice, http.MethodGet, "/api/v2/aiops/incidents?cluster_id=east", nil)
		pages["故障链"] = out.page(alice, http.MethodGet, incident+"/chain", nil)
		pages["方案"] = out.page(alice, http.MethodGet, "/api/v2/plans?cluster_id=east&incident_id="+d.ID, nil)
		pages["调查"] = out.page(alice, http.MethodGet, incident+"/investigation", nil)

		outside["事件工具"] = out.tool("get_incident", map[string]any{"incident_id": d.ID})
		outside["事件列表工具"] = out.tool("get_recent_incidents", map[string]any{"cluster_id": "east"})
		outside["变更工具"] = out.tool("list_changes", map[string]any{"cluster_id": "east"})

		p.repair("orders")
		p.steady(30 * time.Minute)
		if _, err := p.postmortem.Draft(ctx, d.ID, toolbase.SystemActor(3), true); err != nil { // 假模型不写复盘，要的是交给它的材料
			t.Errorf("起草复盘：%v", err)
		}
		if _, err := p.enricher.Summarize(ctx, d.ID); err != nil {
			t.Errorf("摘要：%v", err)
		}
		p.live(2 * time.Minute)
		p.mu.Lock()
		defer p.mu.Unlock()
		outside["交给模型的"] = strings.Join(p.asked, "\n")
		for _, l := range p.lines {
			if l.what == "notify" {
				outside["通知"] += fmt.Sprintln(l.detail)
			}
		}
	}})
	for where, text := range outside {
		for id, email := range emails {
			if strings.Contains(text, email) {
				t.Errorf("%s 里有 #%d 的邮箱：%s", where, id, around(text, email))
			}
		}
	}
	for where, ids := range map[string][]int64{"交给模型的": {alice, bob}, "通知": {alice, bob}, "事件工具": {bob}} {
		for _, id := range ids {
			if !strings.Contains(outside[where], fmt.Sprintf("#%d", id)) {
				t.Errorf("%s 里没有 #%d", where, id)
			}
		}
	}
	for where, ids := range map[string][]int64{"接手的回答": {alice}, "转交的回答": {bob}, "批准的回答": {bob}, "事件详情": {alice, bob}, "事件列表": {bob}, "故障链": {alice, bob}, "方案": {bob}, "调查": {alice}} {
		for _, id := range ids {
			if !strings.Contains(pages[where], emails[id]) {
				t.Errorf("页面 %s 上没有 #%d 的邮箱：%.1500s", where, id, pages[where])
			}
		}
	}
}

// around 找到的那一处前后各几十个字
func around(text, part string) string {
	i := strings.Index(text, part)
	return strings.ToValidUTF8(text[max(i-80, 0):min(i+len(part)+80, len(text))], "")
}
