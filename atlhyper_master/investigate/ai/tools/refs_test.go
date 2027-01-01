package tools

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type fakeIncidentDetails map[string]*aiops.IncidentDetail

func (f fakeIncidentDetails) GetIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	return f[id], nil
}

type fakePlans struct {
	plans map[string][]*model.ActionPlan
	err   error
}

func (f fakePlans) HasProposed(_ context.Context, _, incidentID string) (bool, error) {
	return slices.ContainsFunc(f.plans[incidentID], func(p *model.ActionPlan) bool { return p.Status == model.PlanProposed }), f.err
}

func refsSnapshot() *cluster.ClusterSnapshot {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	apm := make([]cluster.APMTimePoint, 40)
	for i := range apm {
		apm[i] = cluster.APMTimePoint{Timestamp: at.Add(time.Duration(i) * time.Minute), P95Ms: float64(100 + i)}
	}
	snap := &cluster.ClusterSnapshot{
		OTel: &cluster.OTelSnapshot{
			APMTimeSeries:     []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: apm}},
			NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{{NodeName: "worker-1", Points: []cluster.NodeMetricsPoint{{Timestamp: at, MemPct: 71}}}},
		},
	}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-0", Namespace: "data"}, Status: cluster.PodStatus{Phase: "Running", Reason: "CrashLoopBackOff", Restarts: 6}}}
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "checkout", Namespace: "shop", Replicas: 3, Ready: 2}}}
	return snap
}

func TestResolveRefs(t *testing.T) {
	r := NewRefResolver(fakeSnaps{refsSnapshot()}, fakeIncidentDetails{
		"inc-1": {Incident: aiops.Incident{ID: "inc-1", State: "incident", Severity: "critical", SubjectNamespace: "shop", SubjectName: "checkout", StartedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}},
		"inc-2": {Incident: aiops.Incident{ID: "inc-2", State: "recovery", Severity: "high", SubjectName: "worker-1", StartedAt: time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC)}},
	}, fakePlans{plans: map[string][]*model.ActionPlan{"inc-1": {{ID: "p1", Status: model.PlanProposed}}, "inc-2": {{ID: "p2", Status: "succeeded"}}}}, nil)
	all := func(string) bool { return true }
	refs := []toolkit.Ref{
		{Kind: toolkit.RefService, Name: "checkout"},
		{Kind: toolkit.RefService, Name: "checkout"}, // 重复只列一次
		{Kind: toolkit.RefPod, Namespace: "data", Name: "db-0"},
		{Kind: toolkit.RefDeployment, Namespace: "shop", Name: "checkout"},
		{Kind: toolkit.RefNode, Name: "worker-1"},
		{Kind: toolkit.RefIncident, Name: "inc-1"},
		{Kind: toolkit.RefIncident, Name: "inc-2"},
		{Kind: toolkit.RefPod, Namespace: "data", Name: "gone"}, // 快照里没有：不列
	}
	got := r.ResolveRefs(context.Background(), "c1", all, refs)
	if len(got.Refs) != 6 {
		t.Fatalf("去重后 6 个（最多 6 个）：%+v", got.Refs)
	}
	svc := got.Refs[0]
	if svc.Metric != model.ChatRefServiceP95 || svc.Namespace != "shop" || len(svc.Points) != model.ChatRefPoints || *svc.Value != 139 || svc.Points[0] != 110 {
		t.Errorf("服务：命名空间从快照认、最后 30 个点、现在的值是最后一个点：%+v", svc)
	}
	pod := got.Refs[1]
	if pod.Status != "CrashLoopBackOff" || *pod.Value != 6 || len(pod.Points) != 0 {
		t.Errorf("Pod：原因优先、重启次数：%+v", pod)
	}
	dep := got.Refs[2]
	if *dep.Value != 2 || *dep.Of != 3 {
		t.Errorf("Deployment：就绪 / 期望：%+v", dep)
	}
	if got.Refs[3].Metric != model.ChatRefNodeMemory || *got.Refs[3].Value != 71 {
		t.Errorf("节点内存：%+v", got.Refs[3])
	}
	if inc := got.Refs[4]; inc.Status != "incident" || inc.Severity != "critical" {
		t.Errorf("事件：%+v", inc)
	}

	codes := []string{}
	for _, a := range got.Actions {
		codes = append(codes, a.Code+":"+a.Target.Ref)
	}
	if got.Actions[0].PlansUnread || got.Actions[1].PlansUnread {
		t.Errorf("读到了的不标没读到：%+v", got.Actions)
	}
	// 查过的 Deployment 不再配「调副本数」：引用只说明查过它，看不出问题与副本有关
	want := []string{"review_plan:inc-1", "view_chain:inc-2"}
	if len(codes) != len(want) {
		t.Fatalf("按钮：%v", codes)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Errorf("按钮 %d：%s，期望 %s", i, codes[i], want[i])
		}
	}
}

// 按钮写得出是哪一个：事件带主体与开始时刻（同一个主体出过几起时靠时刻分）
func TestResolveRefs_ActionsNameTheIncident(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	r := NewRefResolver(fakeSnaps{refsSnapshot()}, fakeIncidentDetails{
		"inc-1": {Incident: aiops.Incident{ID: "inc-1", SubjectNamespace: "shop", SubjectName: "checkout", StartedAt: at}},
		"inc-2": {Incident: aiops.Incident{ID: "inc-2", SubjectNamespace: "shop", SubjectName: "checkout", StartedAt: at.Add(2 * time.Hour)}},
		"inc-3": {Incident: aiops.Incident{ID: "inc-3", SubjectName: "worker-1", StartedAt: at.Add(time.Hour)}},
	}, fakePlans{}, nil)
	got := r.ResolveRefs(context.Background(), "c1", func(string) bool { return true }, []toolkit.Ref{
		{Kind: toolkit.RefIncident, Name: "inc-1"}, {Kind: toolkit.RefIncident, Name: "inc-2"}, {Kind: toolkit.RefIncident, Name: "inc-3"},
	})
	want := []model.ChatActionTarget{
		{Kind: toolkit.RefIncident, Ref: "inc-1", Name: "shop/checkout", At: "2026-12-01T03:00:00Z"},
		{Kind: toolkit.RefIncident, Ref: "inc-2", Name: "shop/checkout", At: "2026-12-01T05:00:00Z"},
		{Kind: toolkit.RefIncident, Ref: "inc-3", Name: "worker-1", At: "2026-12-01T04:00:00Z"},
	}
	if len(got.Actions) != len(want) {
		t.Fatalf("按钮：%+v", got.Actions)
	}
	for i := range want {
		if got.Actions[i].Target != want[i] {
			t.Errorf("按钮 %d：%+v，期望 %+v", i, got.Actions[i].Target, want[i])
		}
	}
}

func TestResolveRefs_Permissions(t *testing.T) {
	r := NewRefResolver(fakeSnaps{refsSnapshot()}, fakeIncidentDetails{"inc-1": {Incident: aiops.Incident{ID: "inc-1"}}}, fakePlans{err: errors.New("库坏了")}, nil)
	level0 := func(p string) bool { return p == toolkit.PermClusterRead || p == toolkit.PermAIOpsRead }
	got := r.ResolveRefs(context.Background(), "c1", level0, []toolkit.Ref{
		{Kind: toolkit.RefService, Name: "checkout"}, {Kind: toolkit.RefNode, Name: "worker-1"}, {Kind: toolkit.RefIncident, Name: "inc-1"},
	})
	if len(got.Refs) != 1 || got.Refs[0].Kind != toolkit.RefIncident {
		t.Errorf("没有 apm.summary.read / metrics.read 时不列服务曲线与节点曲线：%+v", got.Refs)
	}
	if len(got.Actions) != 1 || got.Actions[0].Code != model.ChatActionViewChain || !got.Actions[0].PlansUnread {
		t.Errorf("方案读不出来时退回看故障链、写明没读到：%+v", got.Actions)
	}
	if none := r.ResolveRefs(context.Background(), "c1", nil, []toolkit.Ref{{Kind: toolkit.RefIncident, Name: "inc-1"}}); len(none.Refs) != 0 || none.Actions == nil {
		t.Error("没有权限检查时一个也不列（数组不是 nil）")
	}
}

// 工具从参数里声明引用：不解析结果文字
func TestToolRefs(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(catalog()...)
	cases := []struct {
		tool, params string
		want         []toolkit.Ref
	}{
		{"query_cluster", `{"action":"get","kind":"Deployment","namespace":"shop","name":"checkout"}`, []toolkit.Ref{{Kind: "deployment", Namespace: "shop", Name: "checkout"}}},
		{"query_cluster", `{"action":"list","kind":"Pod","namespace":"shop"}`, nil},
		{"query_cluster", `{"action":"get_events","kind":"Event","namespace":"data","involved_name":"db-0"}`, []toolkit.Ref{{Kind: "pod", Namespace: "data", Name: "db-0"}}},
		{"query_cluster", `{"action":"get","kind":"Node","name":"worker-1"}`, []toolkit.Ref{{Kind: "node", Name: "worker-1"}}},
		{"get_entity_detail", `{"entity_type":"service","entity_name":"checkout","namespace":"shop"}`, []toolkit.Ref{{Kind: "service", Namespace: "shop", Name: "checkout"}}},
		{"analyze_incident", `{"incident_id":"inc-1"}`, []toolkit.Ref{{Kind: "incident", Name: "inc-1"}}},
		{"query_traces", `{"service":"checkout"}`, []toolkit.Ref{{Kind: "service", Name: "checkout"}}},
		{"list_changes", `{"entity":"_cluster/node/worker-1"}`, []toolkit.Ref{{Kind: "node", Name: "worker-1"}}},
		{"show_figure", `{"kind":"chain","incident_id":"inc-9"}`, []toolkit.Ref{{Kind: "incident", Name: "inc-9"}}},
		{"show_figure", `{"kind":"series","metric":"service.p95","entity_key":"shop/service/checkout"}`, []toolkit.Ref{{Kind: "service", Namespace: "shop", Name: "checkout"}}},
		{"query_slo", `{"domain":"shop.example.com"}`, []toolkit.Ref{{Kind: "ingress", Name: "shop.example.com"}}},
		{"query_slo", `{}`, nil},
		{"get_cluster_risk", `{}`, nil},
		{"query_cluster", `{"action":"get","kind":"Deployment","bogus":1}`, nil}, // 参数不合格：不算引用
	}
	for _, c := range cases {
		var got []toolkit.Ref
		if tool, ok := reg.Lookup(c.tool); ok {
			if r, err := tool.Resolve([]byte(c.params)); err == nil {
				got = r.Refs
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s %s：%+v，期望 %+v", c.tool, c.params, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s %s：%+v，期望 %+v", c.tool, c.params, got[i], c.want[i])
			}
		}
	}
}

// 入口卡片：给域名时取它背后的后端，给后端服务键时对成经过它的域名；各后端的错误率按请求量合成一条
func TestIngressRefCard(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{
		Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web", "shop/api"}}),
		OTel: &cluster.OTelSnapshot{SLOTimeSeries: []cluster.SLOServiceTimeSeries{
			{ServiceName: "shop/web", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 3, ErrorRate: 0}, {Timestamp: at.Add(time.Minute), RPS: 0}}},
			{ServiceName: "shop/api", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 1, ErrorRate: 8}}},
			{ServiceName: "other/x", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 100, ErrorRate: 50}}},
		}},
	}
	cards := ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "shop.example.com"})
	if len(cards) != 1 {
		t.Fatalf("按域名一张：%+v", cards)
	}
	card := cards[0]
	if card.Name != "shop.example.com" || card.Metric != model.ChatRefIngressErrors || card.Unit != "percent" ||
		len(card.Points) != 2 || card.Points[0] != 2 || card.Points[1] != 0 || card.Value == nil || *card.Value != 0 {
		t.Fatalf("按域名：%+v", card)
	}
	byKeys := ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "shop/api"})
	if len(byKeys) != 1 {
		t.Fatalf("按后端服务键一张：%+v", byKeys)
	}
	byKey := byKeys[0]
	if byKey.Name != "shop.example.com" || len(byKey.Points) != 1 || byKey.Points[0] != 8 {
		t.Errorf("按后端服务键对成域名、只取这个后端：%+v", byKey)
	}
	if cards := ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "nowhere.example.com"}); len(cards) != 0 {
		t.Error("对不上的入口不出卡片")
	}
}

// 入口卡片按 query_slo 同一条规则认入口：事件主体的写法（命名空间/ingress/名字）、命名空间/名字都对成工具实际对上的域名；
// 一个服务挂几个域名时每个域名一张；只给名字、不止一个命名空间里有时（工具给候选）不出卡片
func TestIngressRefCards_SameRuleAsQuerySLO(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{
		Routes: cluster.HostRoutesFrom(map[string][]string{
			"shop.example.com": {"shop/web"}, "www.example.com": {"shop/web"}, "api.example.com": {"shop/api"}, "web.example.org": {"blog/web"},
		}),
		OTel: &cluster.OTelSnapshot{SLOTimeSeries: []cluster.SLOServiceTimeSeries{
			{ServiceName: "shop/web", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 2, ErrorRate: 10}}},
			{ServiceName: "shop/api", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 1, ErrorRate: 0}}},
		}},
	}
	names := func(cards []model.ChatRef) string {
		out := []string{}
		for _, c := range cards {
			out = append(out, c.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "shop/ingress/web"})); got != "shop.example.com,www.example.com" {
		t.Errorf("事件主体的写法：对成这个服务的两个域名，实际 %q", got)
	}
	if got := names(ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "shop/api"})); got != "api.example.com" {
		t.Errorf("命名空间/名字：%q", got)
	}
	if got := names(ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "web"})); got != "" {
		t.Errorf("只给名字、两个命名空间里都有：工具给候选，不出卡片，实际 %q", got)
	}
	if got := names(ingressRefCards(snap, toolkit.Ref{Kind: toolkit.RefIngress, Name: "SHOP.example.com"})); got != "shop.example.com" {
		t.Errorf("域名大小写与工具一样不计：%q", got)
	}
}
