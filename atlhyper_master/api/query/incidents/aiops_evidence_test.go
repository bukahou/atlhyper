package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
	logmodel "AtlHyper/model/log"
)

type signalEngine struct {
	chainEngine
	signals []aiops.MemberSignal
}

func (e *signalEngine) GetIncidentSignals(context.Context, string) ([]aiops.MemberSignal, error) {
	return e.signals, nil
}

type fakeEvidenceAgent struct {
	ops, db, logs int
	dbNamespace   string // 最近一次取数据库语句统计时给的命名空间
}

func (f *fakeEvidenceAgent) Operations(context.Context, string, time.Time, time.Time) ([]apm.OperationStats, error) {
	f.ops++
	return []apm.OperationStats{{ServiceName: "web", OperationName: "GET /", SpanCount: 10, ErrorCount: 2}}, nil
}
func (f *fakeEvidenceAgent) DBStats(_ context.Context, _, namespace, _ string, _, _ time.Time) ([]apm.DBOperationStats, error) {
	f.db++
	f.dbNamespace = namespace
	return []apm.DBOperationStats{{DBSystem: "mysql", DBName: "shop", Operation: "SELECT", Table: "orders", P99Ms: 900}}, nil
}
func (f *fakeEvidenceAgent) Logs(context.Context, string, string, string, time.Time, time.Time, int) ([]logmodel.Entry, error) {
	f.logs++
	return []logmodel.Entry{{Severity: "ERROR", Body: "timeout"}}, nil
}

type fakeProfiles struct{ calls int }

func (f *fakeProfiles) List(context.Context, string, string, string, *string) (*model.ProfileList, error) {
	f.calls++
	return &model.ProfileList{Items: []model.ProfileSummary{{Kind: "goroutine", CapturedAt: "2026-12-03T05:00:00Z"}}}, nil
}

type fakeHardware struct{}

func (fakeHardware) GetHardwareHealth(context.Context, string) (*model.HardwareHealthResponse, error) {
	return &model.HardwareHealthResponse{Rows: []model.HardwareRow{{NodeName: "n1"}}}, nil
}

type fakeRightsizing struct{}

func (fakeRightsizing) Rightsizing(context.Context, string) (*model.CapacityRightsizing, error) {
	mem := 6e8
	return &model.CapacityRightsizing{Items: []model.RightsizingItem{{Workload: model.CapacityWorkload{Kind: "StatefulSet", Namespace: "shop", Name: "db"},
		Containers: []model.RightsizingContainer{{Name: "db", Memory: model.ResourceUse{P95: &mem, Max: &mem}}}}}}, nil
}

type onePodSeries struct{ calls int }

func (p *onePodSeries) PodSeries(_ context.Context, _, _, _, _ string, w podmetrics.Window) (*model.PodSeriesView, error) {
	p.calls++
	v := &model.PodSeriesView{}
	for at := w.From; at.Before(w.To); at = at.Add(w.Step) {
		v.Points = append(v.Points, model.PodSeriesPoint{At: at.UTC().Format(time.RFC3339), Value: 5e8, Max: 5e8})
	}
	return v, nil
}

func titles(ev *model.LaneEvidence) map[string]model.EvidenceSection {
	out := map[string]model.EvidenceSection{}
	for _, s := range ev.Sections {
		out[s.Title.Code] = s
	}
	return out
}

// 每种环取它要的几样数（只取这一种）；日志正文、剖析没有权限时不取、只给锁住的标题；Pod 只在被终止过时才取曲线
func TestLaneEvidence_MoreSections(t *testing.T) {
	now := time.Date(2026, 12, 3, 5, 30, 0, 0, time.UTC)
	start := now.Add(-20 * time.Minute)
	web := aiops.IncidentMember{EntityKey: "shop/service/web", EntityType: "service", Namespace: "shop", Name: "web"}
	pod := aiops.IncidentMember{EntityKey: "shop/pod/db-0", EntityType: "pod", Namespace: "shop", Name: "db-0"}
	node := aiops.IncidentMember{EntityKey: "_cluster/node/n1", EntityType: "node", Name: "n1"}
	engine := &signalEngine{chainEngine: chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: start, RootCause: web.EntityKey},
		Members:  []aiops.IncidentMember{web, pod, node},
	}}, signals: []aiops.MemberSignal{
		{EntityKey: web.EntityKey, Metric: "db_pool_saturated", FirstSeen: start},
		{EntityKey: pod.EntityKey, Metric: "restart_count", FirstSeen: start.Add(time.Minute)},
	}}
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-0", Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: "db"}}},
		Events: []cluster.Event{{Type: "Warning", Reason: "OOMKilling", Count: 2, LastTimestamp: start.Add(10 * time.Minute),
			InvolvedObject: kube.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "db-0"}}},
		OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{{Id: "shop/web", Type: "service"}, {Id: "mysql:shop", Type: "database"}},
			Edges: []apm.TopologyEdge{{Source: "shop/web", Target: "mysql:shop", CallCount: 10}},
		}},
	}
	agent, profiles, pods := &fakeEvidenceAgent{}, &fakeProfiles{}, &onePodSeries{}
	q := NewAIOpsQuery(&querytest.MockStoreForK8s{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, engine, nil, nil)
	q.PodSeries, q.Hardware = pods, fakeHardware{}
	q.Evidence = EvidenceSources{Agent: agent, Profiles: profiles, Rightsizing: fakeRightsizing{}}
	guest := model.EvidenceAccess{}
	viewer := model.EvidenceAccess{Can: func(p string) bool { return p != model.EvidencePermInvestigation }}

	ev, err := q.GetLaneEvidence(context.Background(), "inc-1", "shop/runtime/web", now, guest)
	if err != nil {
		t.Fatal(err)
	}
	if s := titles(ev); s[phrases.CodeEvidenceRuntimePeak].Kind == "" || !s[phrases.CodeEvidenceProfileLatest].Locked || profiles.calls != 0 {
		t.Errorf("运行时：访客看最高值，剖析锁住且不取：%+v（取了 %d 次）", ev.Sections, profiles.calls)
	}
	if ev.Why == nil || ev.Why.Phrase.Code != phrases.CodeWhyRootFirst {
		t.Errorf("源头服务从运行时开始：这一行说是源头：%+v", ev.Why)
	}
	if ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", "shop/runtime/web", now, viewer); profiles.calls != 1 || titles(ev)[phrases.CodeEvidenceProfileLatest].Locked {
		t.Errorf("有 profiles.read 才取剖析：%d", profiles.calls)
	}

	ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", "_cluster/database/mysql:shop", now, guest)
	if s := titles(ev); len(s[phrases.CodeEvidenceSlowCalls].Items) != 1 || !s[phrases.CodeEvidenceLogsAtOnset].Locked || agent.db != 1 || agent.logs != 0 {
		t.Errorf("依赖：语句按调用方取，访客的日志锁住且不取：%+v db=%d logs=%d", ev.Sections, agent.db, agent.logs)
	}
	if agent.dbNamespace != "shop" {
		t.Errorf("语句统计按调用方的命名空间取（别的命名空间里同名的服务不混进来）：%q", agent.dbNamespace)
	}
	if ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", "_cluster/database/mysql:shop", now, viewer); agent.logs != 1 || len(titles(ev)[phrases.CodeEvidenceLogsAtOnset].Items) != 1 {
		t.Errorf("有 logs.read 才取日志：%d", agent.logs)
	}

	ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", pod.EntityKey, now, guest)
	mem := titles(ev)[phrases.CodeEvidencePodMemory]
	if pods.calls != 1 || len(mem.Items) != 2 || mem.Items[0].Text.Code != phrases.CodeEvidenceMemoryAtKill || mem.Items[1].Text.Code != phrases.CodeEvidenceMemoryUsage {
		t.Errorf("Pod 被终止过：取一次曲线、给被终止时的值与实际用量：%+v（取了 %d 次）", mem.Items, pods.calls)
	}

	ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", node.EntityKey, now, guest)
	if hw := titles(ev)[phrases.CodeEvidenceHardware]; len(hw.Items) != 1 || hw.Items[0].Text.Code != phrases.CodeNodeHardwareOK {
		t.Errorf("节点：硬件检查：%+v", hw)
	}
	if agent.ops != 0 {
		t.Errorf("没有入口、服务下游时不取接口统计：%d", agent.ops)
	}
}

type planProfiles map[string]*model.Profile

func (p planProfiles) ByRequester(_ context.Context, requestedBy string) (*model.Profile, error) {
	return p[requestedBy], nil
}

// 这起事件为这个服务抓的剖析（抓剖析的方案成功了）：服务一环与运行时一环都有这一节，结论与停得最多的三处；
// 没有 profiles.read 时只给锁住的标题、不取；别的服务、别的事件的方案不算；没有这样的方案时不出这一节
func TestLaneEvidence_IncidentProfile(t *testing.T) {
	now := time.Date(2026, 12, 5, 5, 30, 0, 0, time.UTC)
	start := now.Add(-20 * time.Minute)
	web := aiops.IncidentMember{EntityKey: "shop/service/web", EntityType: "service", Namespace: "shop", Name: "web"}
	engine := &signalEngine{chainEngine: chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: start, RootCause: web.EntityKey},
		Members:  []aiops.IncidentMember{web},
	}}, signals: []aiops.MemberSignal{{EntityKey: web.EntityKey, Metric: "db_pool_saturated", FirstSeen: start}}}
	q := NewAIOpsQuery(&querytest.MockStoreForK8s{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": {}}}, engine, nil, nil)
	capture := `{"kind":"capture_profile","target":{"kind":"Deployment","namespace":"shop","name":"web"},"service":"web","profileKind":"goroutine"}`
	plans := &fakeIncidentPlans{rows: []*database.ActionPlan{
		{ID: "plan-1", ClusterID: "c1", IncidentID: "inc-1", Source: model.PlanSourceProfileSuggestion, Status: model.PlanSucceeded, ChangeJSON: capture},
		{ID: "plan-2", ClusterID: "c1", IncidentID: "inc-1", Source: model.PlanSourceInvestigation, Status: model.PlanSucceeded, ChangeJSON: `{"kind":"restart","target":{"kind":"Deployment","namespace":"shop","name":"web"}}`},
	}}
	top := []model.ProfileTopItem{{Label: model.ProfileLabel{Raw: "database/sql.(*DB).conn"}, Value: 16}, {Label: model.ProfileLabel{Raw: "a"}, Value: 3},
		{Label: model.ProfileLabel{Raw: "b"}, Value: 2}, {Label: model.ProfileLabel{Raw: "c"}, Value: 1}}
	q.Plans = plans
	q.Evidence = EvidenceSources{PlanProfiles: planProfiles{"plan:plan-1": {ProfileSummary: model.ProfileSummary{ID: "prof-1", Kind: "goroutine", CapturedAt: "2026-12-05T05:20:00Z",
		Note: &model.ProfileNote{Code: model.ProfileNoteBlockedOnDB, Params: map[string]any{"count": 16}}}, Top: top}}}
	viewer := model.EvidenceAccess{Can: func(p string) bool { return p != model.EvidencePermInvestigation }}

	for _, key := range []string{web.EntityKey, "shop/runtime/web"} {
		ev, err := q.GetLaneEvidence(context.Background(), "inc-1", key, now, viewer)
		if err != nil {
			t.Fatalf("%s：%v", key, err)
		}
		sec, ok := titles(ev)[phrases.CodeEvidenceProfileForIncident]
		if !ok || sec.Locked || len(sec.Items) != 4 || sec.Items[0].Sub == nil || sec.Items[0].Sub.Code != model.ProfileNoteBlockedOnDB ||
			sec.Items[1].Text.Code != phrases.CodeEvidenceProfileStack || sec.Items[1].Text.Params["where"] != "database/sql.(*DB).conn" {
			t.Errorf("%s：这起事件抓的剖析 %+v", key, sec)
		}
	}
	if ev, _ := q.GetLaneEvidence(context.Background(), "inc-1", web.EntityKey, now, model.EvidenceAccess{}); !titles(ev)[phrases.CodeEvidenceProfileForIncident].Locked {
		t.Error("访客：锁住")
	}
	plans.rows = plans.rows[1:]
	if ev, _ := q.GetLaneEvidence(context.Background(), "inc-1", web.EntityKey, now, viewer); len(titles(ev)[phrases.CodeEvidenceProfileForIncident].Items) != 0 {
		t.Errorf("没有抓剖析的方案：不出这一节 %+v", ev.Sections)
	}
}

// 同名的服务有几个环境、服务的命名空间与 K8s 命名空间不同、别的集群同编号的事件：只取这个集群、这个服务命名空间、这个环境的那一次；
// 方案没记环境（改版前建的）只在没有这个环境的那一份时才用
func TestIncidentProfile_ClusterNamespaceEnvironment(t *testing.T) {
	at := time.Date(2026, 12, 5, 5, 0, 0, 0, time.UTC)
	capture := func(k8sNs, serviceNs, env string) string {
		c := `{"kind":"capture_profile","target":{"kind":"Deployment","namespace":"` + k8sNs + `","name":"web"},"service":"web","profileKind":"goroutine"`
		if serviceNs != "" {
			c += `,"serviceNamespace":"` + serviceNs + `"`
		}
		if env != "" {
			c += `,"environment":"` + env + `"`
		}
		return c + "}"
	}
	plan := func(id, cluster, change string, minute int) *database.ActionPlan {
		return &database.ActionPlan{ID: id, ClusterID: cluster, IncidentID: "inc-1", Source: model.PlanSourceProfileSuggestion, Status: model.PlanSucceeded, ChangeJSON: change,
			UpdatedAt: at.Add(time.Duration(minute) * time.Minute)}
	}
	profileOf := func(rows []*database.ActionPlan, lane model.ChainEntity) string {
		t.Helper()
		profiles := planProfiles{}
		for _, r := range rows {
			profiles["plan:"+r.ID] = &model.Profile{ProfileSummary: model.ProfileSummary{ID: "prof-" + r.ID, Kind: "goroutine", CapturedAt: "2026-12-05T05:20:00Z"},
				Top: []model.ProfileTopItem{{Label: model.ProfileLabel{Raw: r.ID}, Value: 1}}}
		}
		q := &AIOpsQuery{Plans: &fakeIncidentPlans{rows: rows}, Evidence: EvidenceSources{PlanProfiles: profiles}}
		sec, ok := q.incidentProfile(context.Background(), "c1", "inc-1", &model.ChainLane{Entity: lane}, model.EvidenceAccess{Can: func(string) bool { return true }})
		if !ok {
			return ""
		}
		for _, item := range sec.Items {
			if where, _ := item.Text.Params["where"].(string); where != "" {
				return where
			}
		}
		return "?"
	}
	prod, staging := plan("prod", "c1", capture("shop-prod", "shop", "prod"), 1), plan("staging", "c1", capture("shop-staging", "shop", "staging"), 9)
	rows := []*database.ActionPlan{staging, prod, plan("elsewhere", "c2", capture("shop-prod", "shop", "prod"), 20), plan("other-ns", "c1", capture("shop", "billing", "prod"), 21)}
	lane := model.ChainEntity{Namespace: "shop", Name: "web", Environment: "prod"}
	if got := profileOf(rows, lane); got != "prod" {
		t.Errorf("prod 一环要取 prod 那一次，得 %q", got)
	}
	if got := profileOf([]*database.ActionPlan{staging}, lane); got != "" {
		t.Errorf("只抓过 staging 时 prod 一环不出这一节，得 %q", got)
	}
	unknown := plan("unknown-env", "c1", capture("shop", "", ""), 15)
	if got := profileOf([]*database.ActionPlan{unknown, prod}, lane); got != "prod" {
		t.Errorf("有这个环境的那一份时用它，得 %q", got)
	}
	if got := profileOf([]*database.ActionPlan{unknown}, lane); got != "unknown-env" {
		t.Errorf("改版前没记环境的照旧算，得 %q", got)
	}
}
