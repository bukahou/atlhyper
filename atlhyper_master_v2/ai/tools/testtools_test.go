package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// 名单命名空间的名字只用这一个占位：结果里出现它就是漏了
const hiddenNS = "example-testing"

var coverageHidden = testtools.List{Namespaces: testtools.Namespaces{hiddenNS}, EventAPIPrefixes: testtools.EventAPIPrefixes{"testing.example.com/"}}

// hiddenCoverageCalls 每个会返回集群对象的工具怎么调（夹具里都混进了名单命名空间的对象）。
// 新注册的工具不在这里也不在 hiddenCoverageExempt 里时测试失败：新工具自动进这条核对
var hiddenCoverageCalls = map[string]string{
	"get_cluster_overview": `{}`,
	"get_cluster_risk":     `{}`,
	"get_entity_detail":    `{"namespace":"shop","entity_type":"pod","entity_name":"web"}`,
	"get_recent_incidents": `{}`,
	"get_incident":         `{"incident_id":"inc-hidden-0000001"}`,
	"query_errors":         `{"action":"list"}`,
	"query_capacity":       `{}`,
	"query_nodes":          `{}`,
	"query_slo":            `{}`,
	"query_service":        `{"namespace":"shop","name":"gateway"}`,
	"query_routing":        `{"host":"shop.example.com"}`,
	"query_probes":         `{"host":"shop.example.com"}`,
	"list_changes":         `{}`,
	"get_event_history":    `{}`,
	"query_cluster":        `{"action":"get_events","kind":"Event"}`,
	"query_logs":           `{}`,
	"query_traces":         `{}`,
}

// hiddenCoverageExempt 不返回集群对象的工具（理由写清）
var hiddenCoverageExempt = map[string]string{
	"list_clusters":    "只有集群名",
	"analyze_incident": "按事件编号做摘要（摘要的上下文由调查上下文的同一份名单过滤）；编号只能从已过滤的事件列表得到",
	"show_figure":      "交给模型的只有一句话，图给页面上的人",
}

// hiddenCoverageFixture 推荐问题夹具 + 各处混进名单命名空间的对象
func hiddenCoverageFixture() *questionFixture {
	f := newQuestionFixture()
	started := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	f.incidents = append(f.incidents, &aiops.Incident{ID: "inc-hidden-0000001", ClusterID: "c1", State: aiops.StateIncident, Severity: "high",
		Subject: hiddenNS + "/deployment/tool-a", SubjectType: "deployment", SubjectNamespace: hiddenNS, SubjectName: "tool-a", PeakRisk: 0.9, StartedAt: started})
	f.errors.Items = append(f.errors.Items, model.ErrorGroupItem{Fingerprint: "1111111111111111", Service: "tool-a", Namespace: hiddenNS, Count: 9, State: "new", Series: []int64{}})
	f.capacity.Items = append(f.capacity.Items, model.CapacityForecast{Key: "volume:" + hiddenNS + "/data", Kind: model.CapacityKindVolume,
		Subject: model.CapacitySubject{Namespace: hiddenNS, Name: "data"}, Eta: model.CapacityEta{State: model.CapacityEtaNever}})
	f.slo.Domains[0].Services = append(f.slo.Domains[0].Services, model.ServiceSLO{ServiceKey: hiddenNS + "/tool-a", ServiceName: "tool-a", Namespace: hiddenNS, Status: "healthy"})
	f.overview.Alerts.Recent = []cluster.RecentAlert{{Kind: "Pod", Namespace: "shop", Name: "web", Reason: "BackOff"}, {Kind: "Pod", Namespace: hiddenNS, Name: "tool-a", Reason: "BackOff"}}
	f.service.Callees = append(f.service.Callees, model.ServiceCall{Name: "tool-a", Namespace: hiddenNS, Type: "service"})
	return f
}

// hiddenAIOps 风险最高的实体与实体详情的上下游里混着名单命名空间的实体
type hiddenAIOps struct{ fixtureAIOps }

func (hiddenAIOps) GetEntityRisks(string, string, int) []*aiops.EntityRisk {
	return []*aiops.EntityRisk{{EntityKey: hiddenNS + "/pod/tool-a", RFinal: 0.9}, {EntityKey: "shop/pod/web", RFinal: 0.5}}
}
func (hiddenAIOps) GetEntityRisk(_, key string) *aiops.EntityRiskDetail {
	return &aiops.EntityRiskDetail{EntityRisk: aiops.EntityRisk{EntityKey: key, RFinal: 0.5},
		CausalTree:  []*aiops.CausalTreeNode{{EntityKey: "shop/service/web"}, {EntityKey: hiddenNS + "/pod/tool-a"}},
		Propagation: []*aiops.PropagationPath{{From: hiddenNS + "/pod/tool-a", To: key, EdgeType: "calls"}}}
}

type hiddenChanges struct{}

func (hiddenChanges) ListChanges(context.Context, model.ChangeListQuery) (*model.ChangeListResponse, error) {
	return &model.ChangeListResponse{Items: []model.ChangeItem{
		{ID: "c1", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web", Kind: "deployment", Namespace: "shop", Name: "web"}},
		{ID: "c2", Kind: "rollout", Entity: model.ChangeEntity{Key: hiddenNS + "/deployment/tool-a", Kind: "deployment", Namespace: hiddenNS, Name: "tool-a"}},
	}}, nil
}

type hiddenEvents struct{}

func (hiddenEvents) ListByInvolvedResource(context.Context, string, string, string, string) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (hiddenEvents) ListByCluster(context.Context, string, database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return []*database.ClusterEvent{
		{InvolvedKind: "Pod", InvolvedNamespace: "shop", InvolvedName: "web", Reason: "BackOff", Type: "Warning"},
		{InvolvedKind: "Pod", InvolvedNamespace: hiddenNS, InvolvedName: "tool-a", Reason: "BackOff", Type: "Warning"},
	}, nil
}

// hiddenAgent 经 Agent 的查询：事件列表、日志、链路里都混着名单命名空间的行（Agent 端的过滤另有测试，这里按旧版 Agent 不认名单算）
type hiddenAgent struct{ seen []*model.CreateCommandRequest }

func (a *hiddenAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	a.seen = append(a.seen, req)
	out := `{}`
	switch req.Action {
	case command.ActionDynamic:
		out = `{"kind":"EventList","items":[
		 {"metadata":{"namespace":"shop","name":"e1"},"involvedObject":{"kind":"Pod","namespace":"shop","name":"web","apiVersion":"v1"},"reason":"BackOff"},
		 {"metadata":{"namespace":"` + hiddenNS + `","name":"e2"},"involvedObject":{"kind":"Pod","namespace":"` + hiddenNS + `","name":"tool-a","apiVersion":"v1"},"reason":"BackOff"},
		 {"metadata":{"namespace":"shop","name":"e3"},"involvedObject":{"kind":"PodFault","namespace":"shop","name":"f","apiVersion":"testing.example.com/v1"},"reason":"Applied"}]}`
	case command.ActionQueryLogs:
		out = `{"logs":[{"body":"ok","serviceName":"web","resource":{"k8s.namespace.name":"shop"}},
		 {"body":"tool","serviceName":"tool-a","resource":{"k8s.namespace.name":"` + hiddenNS + `"}}],"total":2,"facets":{}}`
	case command.ActionQueryTraces:
		out = `[{"traceId":"t1","rootService":"web","namespace":"shop"},{"traceId":"t2","rootService":"tool-a","namespace":"` + hiddenNS + `"}]`
	}
	return &command.Result{Success: true, Output: out}, nil
}

func hiddenCoverageRegistry(f *questionFixture, agent *hiddenAgent) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	Register(reg, Deps{
		Overview:  fakeOverviewReader{overviews: map[string]*cluster.ClusterOverview{"c1": f.overview}},
		Snapshots: fakeSnaps{f.snapshot},
		SLORoutes: fakeSLORoutes{},
		AIOps:     hiddenAIOps{fixtureAIOps{f.incidents}},
		SLOView:   fixturePages{f},
		Errors:    &fixtureErrors{f: f},
		Capacity:  fixturePages{f},
		Nodes:     fixturePages{f},
		Services:  fixturePages{f},
		Incidents: fixturePages{f},
		Changes:   hiddenChanges{},
		Events:    hiddenEvents{},
		Commands:  agent, ToolTimeout: time.Second,
		Probes: &fakeProbes{},
	})
	return reg
}

// 对话、深度分析、复盘：每个返回集群对象的工具的结果里都没有名单命名空间（点名查的按查不到回答）；MCP 照常看得到（阳性对照）
func TestEveryToolHidesTestToolNamespaces(t *testing.T) {
	f := hiddenCoverageFixture()
	agent := &hiddenAgent{}
	reg := hiddenCoverageRegistry(f, agent)
	for _, tool := range reg.Tools() {
		if _, ok := hiddenCoverageCalls[tool.Name()]; !ok {
			if _, exempt := hiddenCoverageExempt[tool.Name()]; !exempt {
				t.Errorf("新工具 %s 没有进名单核对：在 hiddenCoverageCalls 里写怎么调（或在 hiddenCoverageExempt 里写为什么不返回集群对象）", tool.Name())
			}
		}
	}
	b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{TestTools: coverageHidden})
	if err != nil {
		t.Fatal(err)
	}
	mcpSaw := false
	for _, c := range everyChannel() {
		for name, params := range hiddenCoverageCalls {
			if _, ok := reg.Lookup(name); !ok {
				t.Errorf("夹具没注册 %s", name)
				continue
			}
			res, err := b.Invoke(context.Background(), c, toolbase.Call{ClusterID: "c1", Name: name, Params: params})
			if c.Channel == toolbase.ChannelMCP {
				if err == nil && strings.Contains(res.ForModel, hiddenNS) {
					mcpSaw = true
				}
				continue
			}
			if err != nil {
				// 点名查名单里的对象：与查不到同样的回答（各工具自己的「查不到」：ErrNotFound 或参数里的对象不存在）
				if !(errors.Is(err, toolkit.ErrNotFound) || errors.Is(err, toolkit.ErrInvalidParams)) || strings.Contains(err.Error(), "名单") {
					t.Errorf("%s %s：%v", c.Channel, name, err)
				}
				continue
			}
			if strings.Contains(res.ForModel, hiddenNS) || strings.Contains(res.ForModel, "testing.example.com") {
				t.Errorf("%s %s：结果里有名单里的对象：%s", c.Channel, name, res.ForModel)
			}
		}
	}
	if !mcpSaw {
		t.Error("阳性对照：MCP 应看得到名单命名空间里的对象")
	}
	// 经 Agent 的列表与事件：名单随指令带给 Agent；MCP 的指令不带
	var withHidden, without int
	for _, req := range agent.seen {
		if _, ok := req.Params["hidden"]; ok {
			withHidden++
		} else if req.Action == command.ActionDynamic {
			without++
		}
	}
	if withHidden == 0 || without == 0 {
		t.Errorf("对话 / 分析 / 复盘的事件查询应带名单、MCP 的不带：带 %d、不带 %d", withHidden, without)
	}
}

// 点名查名单命名空间里的服务：对话里与链路中没有这个服务同样的回答；MCP 照常拿到（阳性对照）
func TestQueryServiceNamedHiddenIsMissing(t *testing.T) {
	f := hiddenCoverageFixture()
	f.service.Service.Namespace = hiddenNS
	reg := hiddenCoverageRegistry(f, &hiddenAgent{})
	b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{TestTools: coverageHidden})
	if err != nil {
		t.Fatal(err)
	}
	call := toolbase.Call{ClusterID: "c1", Name: "query_service", Params: `{"namespace":"` + hiddenNS + `","name":"gateway"}`}
	missing := toolbase.Call{ClusterID: "c1", Name: "query_service", Params: `{"namespace":"nowhere","name":"gateway"}`}
	chans := everyChannel()
	_, hiddenErr := b.Invoke(context.Background(), chans[0], call)
	_, missingErr := b.Invoke(context.Background(), chans[0], missing)
	if hiddenErr == nil || missingErr == nil || strings.ReplaceAll(hiddenErr.Error(), hiddenNS, "nowhere") != missingErr.Error() {
		t.Fatalf("应与不存在的服务同样回答：%v / %v", hiddenErr, missingErr)
	}
	if res, err := b.Invoke(context.Background(), chans[3], call); err != nil || !strings.Contains(res.ForModel, "gateway") {
		t.Fatalf("MCP 应照常拿到：%v", err)
	}
}
