package mcpserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// fakeIncidents 一起事件 inc-a（有调查结论；之后又查了一次没查完），别的编号都没有
type fakeIncidents struct{}

func (fakeIncidents) GetAIOpsIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

func (fakeIncidents) GetAIOpsIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	if id != "inc-a" {
		return nil, nil
	}
	return &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-a", ClusterID: "c1", Subject: "_cluster/host/a.example.com", Severity: "high"},
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemInvestigationFailed, Actor: "bob", Note: "看一下 DNS",
			Failure: &aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis, Trigger: "manual", ErrorCode: "ai_budget_exhausted", RejectedParts: []string{},
				Rejections: []aiops.InvestigationRejectedPoint{{Round: 2, Field: "proposals[0].change.image", Section: "change", Category: "invalid_value", Detail: "写成 shop/web:latest"}}}}}}, nil
}

func (fakeIncidents) GetIncidentInvestigation(_ context.Context, id string, _ func(string) bool) (*model.IncidentInvestigation, error) {
	return &model.IncidentInvestigation{Status: model.InvestigationDone, ReportID: 43, StartedAt: "2026-12-07T13:30:00Z", Structured: true,
		Findings: model.InvestigationFindings{Summary: "入口一起打不开", RootCause: model.InvestigationRoot{Statement: "隧道断了"}, Confidence: 0.8,
			Confirmed: []model.InvestigationPoint{{Statement: "几个域名同时失败", Basis: "探测"}}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}},
		Steps: []model.InvestigationStep{{Round: 1, Tool: "query_probes", Target: "a.example.com", Summary: "连续失败"}},
		LastFailure: &model.InvestigationFailure{ErrorCode: "ai_budget_exhausted", StartedAt: "2026-12-07T15:30:00Z", RequestedBy: "bob", Note: "看一下 DNS",
			RejectedParts: []string{}}}, nil
}

func (fakeIncidents) GetIncidentConditionTarget(context.Context, *aiops.Incident) *model.ConditionTargetView {
	return nil
}

// newIncidentHarness 真实的工具目录与开放名单、真实的权限表（0 / 1 / 2 级令牌），两个集群在上报
func newIncidentHarness(t *testing.T) *harness {
	t.Helper()
	reg := toolkit.NewRegistry()
	aitools.Register(reg, aitools.Deps{Incidents: fakeIncidents{}})
	h := &harness{
		clusters: &fakeClusters{ids: []string{"c1", "c2"}},
		audit:    &auditRecorder{},
		auth: &fakeAuthenticator{callers: map[string]apitoken.Caller{
			tokenLevel0: {UserID: 7, Username: "svc-zero", Level: 0, TokenName: "t0"},
			tokenLevel1: {UserID: 8, Username: "svc-one", Level: 1, TokenName: "t1"},
			tokenLevel2: {UserID: 9, Username: "svc-two", Level: 2, TokenName: "t2"},
		}},
	}
	base, err := toolbase.NewToolBase(reg, h.audit, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server, err := newServer(Config{
		Version: "test", Tools: reg, Base: base, Authenticator: h.auth, Programs: &fakePrograms{}, Clusters: h.clusters, Audit: h.audit,
		Allowed: func(level int, permission string) bool {
			return middleware.Allowed(level, middleware.Permission(permission))
		},
		Levels: []int{0, 1, 2}, MaxResultRunes: 20000,
	}, exposedTools)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	h.url = ts.URL + "/mcp"
	return h
}

// MCP 读一起事件：名单里有 get_incident（0 级就看得到；不用指定集群）；调查结论只给有网页调查接口同样权限（ai.analyze）的调用方：
// 2 级拿得到结论（根因、把握、做过的各步、时间、最近一次没查完）；0 级 / 1 级拿到事件、结论为空并标明无权限；
// 不存在的事件编号是参数错（不是空结果）
func TestMCP_GetIncidentWithConclusionByLevel(t *testing.T) {
	if !slices.Contains(exposedTools, "get_incident") {
		t.Fatal("开放名单里要有 get_incident")
	}
	h := newIncidentHarness(t)
	for _, token := range []string{tokenLevel0, tokenLevel1, tokenLevel2} {
		if !slices.Contains(toolNames(t, h.mustConnect(t, token)), "get_incident") {
			t.Errorf("%s 看不到 get_incident", token)
		}
	}

	read := func(token string) map[string]any {
		t.Helper()
		result := callTool(t, h.mustConnect(t, token), "get_incident", map[string]any{"incident_id": "inc-a"})
		if result.IsError {
			t.Fatalf("%s：%s", token, resultText(result))
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(resultText(result)), &out); err != nil {
			t.Fatalf("%s：%v %s", token, err, resultText(result))
		}
		return out
	}

	full := read(tokenLevel2)
	conclusion, ok := full["conclusion"].(map[string]any)
	if !ok || conclusion["rootCause"] != "隧道断了" || conclusion["confidencePct"] != float64(80) || conclusion["at"] != "2026-12-07T13:30:00Z" {
		t.Fatalf("2 级拿得到结论：%v", full)
	}
	if steps, _ := conclusion["steps"].([]any); len(steps) != 1 {
		t.Errorf("做过的各步：%v", conclusion["steps"])
	}
	if last, _ := conclusion["lastFailure"].(map[string]any); last["errorCode"] != "ai_budget_exhausted" || last["note"] != "看一下 DNS" {
		t.Errorf("最近一次没查完：%v", conclusion["lastFailure"])
	}

	for _, token := range []string{tokenLevel0, tokenLevel1} {
		out := read(token)
		if out["id"] != "inc-a" || out["conclusion"] != nil || out["conclusionHidden"] != true {
			t.Errorf("%s：拿到事件、结论为空并标明无权限：%v", token, out)
		}
	}

	missing := callTool(t, h.mustConnect(t, tokenLevel2), "get_incident", map[string]any{"incident_id": "inc-nope"})
	if !missing.IsError || missing.Meta[MetaErrorCode] != CodeInvalidParams {
		t.Errorf("不存在的事件编号：%v %s", missing.Meta, resultText(missing))
	}
}

// 时间线里谁做的（调查没有完成那一条的谁点的、补充说明，与认领转交同一类）只给能看操作人的调用方（与事件接口同一个权限）：
// 0 级只拿到这一条与原因，1 级起带上人与说明
func TestMCP_GetIncidentTimelineOperatorsByLevel(t *testing.T) {
	h := newIncidentHarness(t)
	item := func(token string) map[string]any {
		t.Helper()
		result := callTool(t, h.mustConnect(t, token), "get_incident", map[string]any{"incident_id": "inc-a"})
		var out map[string]any
		if err := json.Unmarshal([]byte(resultText(result)), &out); err != nil {
			t.Fatalf("%s：%v %s", token, err, resultText(result))
		}
		tl, _ := out["timeline"].([]any)
		if len(tl) != 1 {
			t.Fatalf("%s：时间线 %v", token, out["timeline"])
		}
		it, _ := tl[0].(map[string]any)
		return it
	}
	zero := item(tokenLevel0)
	if zero["kind"] != aiops.TimelineItemInvestigationFailed || zero["actor"] != nil || zero["note"] != nil {
		t.Errorf("0 级不带人与说明：%v", zero)
	}
	if f, _ := zero["failure"].(map[string]any); f["errorCode"] != "ai_budget_exhausted" {
		t.Errorf("0 级照样有原因：%v", zero)
	}
	if one := item(tokenLevel1); one["actor"] != "bob" || one["note"] != "看一下 DNS" {
		t.Errorf("1 级带上人与说明：%v", one)
	}
	// 被退回各处的原因与调查结论同一个权限（2 级）：位置、栏、类别照给
	rejection := func(it map[string]any) map[string]any {
		f, _ := it["failure"].(map[string]any)
		list, _ := f["rejections"].([]any)
		if len(list) != 1 {
			t.Fatalf("被退回的各处：%v", f)
		}
		p, _ := list[0].(map[string]any)
		return p
	}
	for _, token := range []string{tokenLevel0, tokenLevel1} {
		if p := rejection(item(token)); p["detail"] != "" || p["field"] != "proposals[0].change.image" || p["category"] != "invalid_value" || p["section"] != "change" {
			t.Errorf("%s 不给原因、照给位置：%v", token, p)
		}
	}
	if p := rejection(item(tokenLevel2)); p["detail"] != "写成 shop/web:latest" {
		t.Errorf("2 级给原因：%v", p)
	}
}
