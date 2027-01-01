package tools

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/slo"
	"AtlHyper/model_v3/testtools"
)

// 名单命名空间的名字只用这一个占位：结果里出现它就是漏了
const hiddenNS = "example-testing"

var coverageHidden = testtools.List{Namespaces: testtools.Namespaces{hiddenNS}, EventAPIPrefixes: testtools.EventAPIPrefixes{"testing.example.com/"}}

// hiddenCoverageCalls 每个会返回集群对象的工具怎么调（夹具里都混进了名单命名空间的对象）。
// 新注册的工具不在这里也不在 hiddenCoverageExempt 里时测试失败：新工具自动进这条核对
var hiddenCoverageCalls = map[string]string{
	"get_cluster_overview":   `{}`,
	"get_cluster_risk":       `{}`,
	"get_entity_detail":      `{"namespace":"shop","entity_type":"pod","entity_name":"web"}`,
	"get_recent_incidents":   `{}`,
	"get_incidents_overview": `{}`,
	"get_incident":           `{"incident_id":"inc-hidden-0000001"}`,
	"query_errors":           `{"action":"list"}`,
	"query_capacity":         `{}`,
	"query_nodes":            `{}`,
	"query_middleware":       `{}`,
	"query_programs":         `{"name":"node-1"}`,
	"query_environment":      `{}`,
	"query_slo":              `{}`,
	"query_service":          `{"namespace":"shop","name":"gateway"}`,
	"query_routing":          `{}`,
	"query_probes":           `{"host":"shop.example.com"}`,
	"list_changes":           `{}`,
	"get_event_history":      `{}`,
	"query_cluster":          `{"action":"get_events","kind":"Event"}`,
	"query_logs":             `{}`,
	"query_traces":           `{}`,
}

// hiddenCoverageExempt 不返回集群对象的工具（理由写清）
var hiddenCoverageExempt = map[string]string{
	"list_clusters":    "只有集群名",
	"analyze_incident": "按事件编号做摘要（摘要的上下文由调查上下文的同一份名单过滤）；编号只能从已过滤的事件列表得到",
	"query_machines":   "只有不在集群里的机器，它们没有命名空间",
	"query_platform":   "只有节点名、盘名与集群 DNS 的 Pod 名，都不在名单命名空间里",
	"show_figure":      "交给模型的只有一句话，图给页面上的人",
	"list_advice":      "内容是模型自己写的建议，不读数据",
}

// hiddenCoverageFixture 推荐问题夹具 + 各处混进名单命名空间的对象
func hiddenCoverageFixture() *questionFixture { return coverageFixture(true) }

// coverageFixture 推荐问题夹具 + 名单外的几处对象；withHidden 时各处再混进名单命名空间的对象（汇总里的数按混进之后算，像真的读到的那样）
func coverageFixture(withHidden bool) *questionFixture {
	f := newQuestionFixture()
	f.overview.Alerts.Recent = []model.RecentAlert{{Kind: "Pod", Namespace: "shop", Name: "web", Reason: "BackOff"}}
	f.snapshot.Routes = []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/gateway"}}}
	if !withHidden {
		return f
	}
	started := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	f.incidents = append(f.incidents, &aiops.Incident{ID: "inc-hidden-0000001", ClusterID: "c1", State: aiops.StateIncident, Severity: "high",
		Subject: hiddenNS + "/deployment/tool-a", SubjectType: "deployment", SubjectNamespace: hiddenNS, SubjectName: "tool-a", PeakRisk: 0.9, StartedAt: started})
	errs := *f.errors
	errs.Items = append(append([]model.ErrorGroupItem{}, errs.Items...), model.ErrorGroupItem{Fingerprint: "1111111111111111", Service: "tool-a", Namespace: hiddenNS, Count: 9, State: "new", Series: []int64{}})
	errs.Summary.Kinds++
	errs.Summary.Occurrences += 9
	f.errors = &errs
	capa := *f.capacity
	capa.Items = append([]model.CapacityForecast{{Key: "volume:" + hiddenNS + "/data", Kind: model.CapacityKindVolume,
		Subject: model.CapacitySubject{Namespace: hiddenNS, Name: "data"}, Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: f64(3)}}}, capa.Items...)
	capa.Summary.First = &model.CapacityFirst{Key: "volume:" + hiddenNS + "/data", Days: 3}
	capa.NearLimit = model.CapacityNearLimit{Items: []aiops.MemoryNearLimit{{Type: "deployment", Namespace: hiddenNS, Name: "tool-a"}}, Total: 1}
	f.capacity = &capa
	f.throttled.Total++
	f.throttled.Items = append([]model.ThrottledContainer{{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: hiddenNS, Name: "tool-a"}, Container: "app", Pct: 80}}, f.throttled.Items...)
	f.slo.Domains[0].Services = append(f.slo.Domains[0].Services, model.ServiceSLO{ServiceKey: hiddenNS + "/tool-a", ServiceName: "tool-a", Namespace: hiddenNS, Status: "healthy"})
	f.overview.Alerts.Recent = append(f.overview.Alerts.Recent, model.RecentAlert{Kind: "Pod", Namespace: hiddenNS, Name: "tool-a", Reason: "BackOff"})
	f.service.Callees = append(f.service.Callees, model.ServiceCall{Name: "tool-a", Namespace: hiddenNS, Type: "service"})
	f.snapshot.Routes = append(f.snapshot.Routes, cluster.HostRoute{Host: "tool.example.com", Backends: []string{hiddenNS + "/tool-a"}})
	return f
}

// hiddenAIOps 风险最高的实体与实体详情的上下游里混着名单命名空间的实体（withHidden 时）
type hiddenAIOps struct {
	fixtureAIOps
	withHidden bool
}

func (a hiddenAIOps) GetEntityRisks(string, string, int) []*aiops.EntityRisk {
	out := []*aiops.EntityRisk{{EntityKey: "shop/pod/web", RFinal: 0.5}}
	if a.withHidden {
		out = append([]*aiops.EntityRisk{{EntityKey: hiddenNS + "/pod/tool-a", RFinal: 0.9}}, out...)
	}
	return out
}
func (a hiddenAIOps) GetEntityRisk(_, key string) *aiops.EntityRiskDetail {
	if key != "shop/pod/web" && !(a.withHidden && key == hiddenNS+"/pod/tool-a") {
		return nil
	}
	d := &aiops.EntityRiskDetail{EntityRisk: aiops.EntityRisk{EntityKey: key, RFinal: 0.5},
		CausalTree: []*aiops.CausalTreeNode{{EntityKey: "shop/service/web"}}}
	if a.withHidden {
		d.CausalTree = append(d.CausalTree, &aiops.CausalTreeNode{EntityKey: hiddenNS + "/pod/tool-a"})
		d.Propagation = []*aiops.PropagationPath{{From: hiddenNS + "/pod/tool-a", To: key, EdgeType: "calls"}}
	}
	return d
}

// hiddenEnvironment 环境体检：真的那份判断，事实里混进名单命名空间的日志、工作负载、入口后端、域名（withHidden 时）
func hiddenEnvironment(withHidden bool) *envcheck.Service {
	w := environmentWorld{withHidden}
	return envcheck.NewEnvironmentService(envcheck.Sources{Store: w, Freshness: w, Probes: w}, nil)
}

type environmentWorld struct{ withHidden bool }

func (w environmentWorld) ListAgents() ([]agent.AgentInfo, error) {
	return []agent.AgentInfo{{ClusterID: "c1", Status: agent.StatusOnline}}, nil
}

func (w environmentWorld) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	doubled := func(namespace, name string) cluster.LogSource {
		return cluster.LogSource{Namespace: namespace, Workload: "Deployment/" + name, Container: 100, App: 100}
	}
	logs := &cluster.ContainerLogSources{Namespaces: []string{"shop"}, Received: []cluster.LogSource{doubled("shop", "web")}}
	env := &cluster.Environment{ContainerLogs: logs, IngressClasses: []cluster.EnvironmentClass{{Name: "traefik", Controller: "traefik.io/ingress-controller"}},
		Scrapes: &cluster.CollectorScrapes{Ingress: true}, IngressScrapes: []cluster.IngressScrape{{Kind: cluster.IngressTraefik, Reached: 1, Backends: 1}}}
	otel := &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/web", TotalRequests: 9}}}
	snap := &cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: coverageSeen, Environment: env, OTel: otel,
		Namespaces: []cluster.Namespace{{Summary: cluster.NamespaceSummary{Name: "shop"}}},
		Routes:     []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}}}
	if w.withHidden {
		logs.Namespaces, logs.Received = append(logs.Namespaces, hiddenNS), append(logs.Received, doubled(hiddenNS, "tool-a"))
		otel.SLOIngress = append(otel.SLOIngress, slo.IngressSLO{ServiceKey: hiddenNS + "/tool-a", TotalRequests: 9})
		snap.Namespaces = append(snap.Namespaces, cluster.Namespace{Summary: cluster.NamespaceSummary{Name: hiddenNS}})
		snap.Routes = append(snap.Routes, cluster.HostRoute{Host: hiddenNS + ".example.com", Backends: []string{hiddenNS + "/tool-a"}})
	}
	return snap, nil
}

func (w environmentWorld) GetSignalFreshness(context.Context, string) (*model.FreshnessResponse, error) {
	return nil, nil
}

func (w environmentWorld) ProbeStatuses(context.Context, string) ([]model.ProbeHostStatus, error) {
	out := []model.ProbeHostStatus{{Host: "shop.example.com", Known: true, InsideBlocked: true}}
	if w.withHidden {
		out = append(out, model.ProbeHostStatus{Host: hiddenNS + ".example.com", Known: true, InsideBlocked: true})
	}
	return out, nil
}

type hiddenChanges struct{ withHidden bool }

func (c hiddenChanges) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	all := []model.ChangeItem{{ID: "c1", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web", Kind: "deployment", Namespace: "shop", Name: "web"}}}
	if c.withHidden {
		all = append(all, model.ChangeItem{ID: "c2", Kind: "rollout", Entity: model.ChangeEntity{Key: hiddenNS + "/deployment/tool-a", Kind: "deployment", Namespace: hiddenNS, Name: "tool-a"}})
	}
	out := &model.ChangeListResponse{Items: []model.ChangeItem{}}
	for _, it := range all {
		if (q.EntityKey != "" && q.EntityKey != it.Entity.Key) || (q.Namespace != "" && q.Namespace != it.Entity.Namespace) {
			continue
		}
		out.Items = append(out.Items, it)
	}
	out.Total = int64(len(out.Items))
	return out, nil
}

// hiddenEvents 持久化的 K8s Warning 事件（withHidden 时混进名单命名空间的行）
type hiddenEvents struct{ withHidden bool }

// coverageSeen 夹具里事件的时刻（在默认回看窗口内，几次调用取同一个值）
var coverageSeen = time.Now().Add(-10 * time.Minute).Truncate(time.Second).UTC()

func (e hiddenEvents) rows() []*database.ClusterEvent {
	seen := coverageSeen
	out := []*database.ClusterEvent{{InvolvedKind: "Pod", InvolvedNamespace: "shop", InvolvedName: "web", Reason: "BackOff", Type: "Warning", Count: 3, FirstTimestamp: seen, LastTimestamp: seen}}
	if e.withHidden {
		for _, name := range []string{"tool-a", "tool-b"} {
			out = append(out, &database.ClusterEvent{InvolvedKind: "Pod", InvolvedNamespace: hiddenNS, InvolvedName: name, Reason: "BackOff", Type: "Warning", Count: 4, FirstTimestamp: seen, LastTimestamp: seen})
		}
	}
	return out
}
func (e hiddenEvents) ListByInvolvedResource(_ context.Context, _, kind, namespace, name string) ([]*database.ClusterEvent, error) {
	var out []*database.ClusterEvent
	for _, r := range e.rows() {
		if r.InvolvedKind == kind && r.InvolvedNamespace == namespace && r.InvolvedName == name {
			out = append(out, r)
		}
	}
	return out, nil
}
func (e hiddenEvents) ListByCluster(context.Context, string, database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return e.rows(), nil
}

// hiddenAgent 经 Agent 的查询：事件列表、日志、链路里都混着名单命名空间的行（withHidden 时）。
// honorsHidden 为假时按旧版 Agent 不认随指令带去的名单算（Agent 端的过滤另有测试）；为真时按新版 Agent 去掉名单里的行
type hiddenAgent struct {
	seen         []*model.CreateCommandRequest
	withHidden   bool
	honorsHidden bool
}

func (a *hiddenAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	a.seen = append(a.seen, req)
	hidden := a.withHidden && !(a.honorsHidden && agentGotHidden(req))
	out := `{}`
	switch req.Action {
	case command.ActionDynamic:
		if verb, _ := req.Params["command"].(string); verb == "get" || verb == "describe" {
			// 原始对象：Pod 上带测试工具写的注解与一个别的注解（Agent 端的去除另有测试；这里按旧版 Agent 原样给，看主控那一道）
			return &command.Result{Success: true, Output: annotatedObject(req.TargetKind, req.TargetNamespace, req.TargetName)}, nil
		}
		items := []string{`{"metadata":{"namespace":"shop","name":"e1"},"involvedObject":{"kind":"Pod","namespace":"shop","name":"web","apiVersion":"v1"},"reason":"BackOff"}`}
		if hidden {
			items = append(items,
				`{"metadata":{"namespace":"`+hiddenNS+`","name":"e2"},"involvedObject":{"kind":"Pod","namespace":"`+hiddenNS+`","name":"tool-a","apiVersion":"v1"},"reason":"BackOff"}`,
				`{"metadata":{"namespace":"shop","name":"e3"},"involvedObject":{"kind":"PodFault","namespace":"shop","name":"f","apiVersion":"testing.example.com/v1"},"reason":"Applied"}`)
		}
		if req.TargetNamespace != "" {
			items = slices.DeleteFunc(items, func(s string) bool { return !strings.Contains(s, `"namespace":"`+req.TargetNamespace+`","name":"e`) })
		}
		out = `{"kind":"EventList","items":[` + strings.Join(items, ",") + `]}`
	case command.ActionQueryLogs:
		logs := []string{`{"body":"ok","serviceName":"web","resource":{"k8s.namespace.name":"shop"}}`}
		if hidden {
			logs = append(logs, `{"body":"tool","serviceName":"tool-a","resource":{"k8s.namespace.name":"`+hiddenNS+`"}}`)
		}
		out = `{"logs":[` + strings.Join(logs, ",") + `],"total":` + strconv.Itoa(len(logs)) + `,"facets":{}}`
	case command.ActionQueryTraces:
		traces := []string{`{"traceId":"t1","rootService":"web","namespace":"shop"}`}
		if hidden {
			traces = append(traces, `{"traceId":"t2","rootService":"tool-a","namespace":"`+hiddenNS+`"}`)
		}
		out = `[` + strings.Join(traces, ",") + `]`
	}
	return &command.Result{Success: true, Output: out}, nil
}

// agentGotHidden 这条指令带了测试工具名单（经 Agent 的列表、事件带 hidden；日志带 hidden_namespaces）
func agentGotHidden(req *model.CreateCommandRequest) bool {
	if _, ok := req.Params["hidden"]; ok {
		return true
	}
	ns, _ := req.Params["hidden_namespaces"].([]any)
	return len(ns) > 0
}

func hiddenCoverageRegistry(f *questionFixture, agent *hiddenAgent) *toolkit.Registry {
	withHidden := len(f.incidents) > len(newQuestionFixture().incidents)
	reg := toolkit.NewRegistry()
	Register(reg, Deps{
		Overview:    fakeOverviewReader{overviews: map[string]*model.ClusterOverview{"c1": f.overview}},
		Snapshots:   fakeSnaps{f.snapshot},
		SLORoutes:   fakeSLORoutes{},
		AIOps:       hiddenAIOps{fixtureAIOps{f.incidents}, withHidden},
		SLOView:     fixturePages{f},
		Errors:      &fixtureErrors{f: f},
		Capacity:    fixturePages{f},
		Nodes:       fixturePages{f},
		Middleware:  hiddenMiddleware{withHidden},
		Environment: hiddenEnvironment(withHidden),
		Services:    fixturePages{f},
		Incidents:   fixturePages{f},
		// 事件汇总与列表同一个夹具
		IncidentsOverview: fixturePages{f},
		Changes:           hiddenChanges{withHidden},
		Events:            hiddenEvents{withHidden},
		Commands:          agent, ToolTimeout: time.Second,
		Probes: &fakeProbes{},
	})
	return reg
}

// 对话、深度分析、复盘：每个返回集群对象的工具的结果里都没有名单命名空间（点名查的按查不到回答）；MCP 照常看得到（阳性对照）
func TestEveryToolHidesTestToolNamespaces(t *testing.T) {
	f := hiddenCoverageFixture()
	agent := &hiddenAgent{withHidden: true}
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
	reg := hiddenCoverageRegistry(f, &hiddenAgent{withHidden: true})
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
