package alertcond_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/detect/aiops/expected"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/notify/alert"
	"AtlHyper/atlhyper_master/notify/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

const rebootCluster = "c1"

// rebootWorld 每周一 07:00 路由器重启那几分钟：真的引擎（从快照评分到状态机）、真的告警条件与自带检测、真的通知来源与
// 自动调查的入口，同一个 SQLite；只有快照、探测、时钟与模型是假的
type rebootWorld struct {
	t      *testing.T
	db     *database.DB
	clock  time.Time
	store  datahub.Store
	engine aiops.Engine
	conds  *alertcond.Service
	// podsDown 几个工作负载的 Pod 没就绪；hostsDown 从什么时候起打不开的域名
	podsDown  bool
	hostsDown map[string]time.Time
	alerts    []alert.Alert // 交给通知管道的告警
	aiCalls   atomic.Int32  // 自动调查真要查的次数
}

func (w *rebootWorld) Submit(a alert.Alert) bool { w.alerts = append(w.alerts, a); return true }
func (w *rebootWorld) SubmitDeferred(build func(*database.NotifyPolicy) (alert.Alert, bool)) bool {
	policy, err := w.db.NotifyPolicy.Get(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	if a, ok := build(policy); ok {
		w.alerts = append(w.alerts, a)
	}
	return true
}

func (w *rebootWorld) Enabled(model.DetectorKey) bool { return true }
func (w *rebootWorld) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: rebootCluster, Status: agentmodel.StatusOnline}}, nil
}

func (w *rebootWorld) ProbeSeriesSince(context.Context, string, string, time.Duration, time.Duration) (*model.ProbeSeries, error) {
	return nil, nil
}

func (w *rebootWorld) ProbeStatuses(context.Context, string) ([]model.ProbeHostStatus, error) {
	var out []model.ProbeHostStatus
	for i := range 17 {
		st := model.ProbeHostStatus{Host: hostOf(i), Known: true}
		if since, ok := w.hostsDown[st.Host]; ok && w.clock.After(since) {
			st.ConsecutiveFailures, st.FailAfter = int(w.clock.Sub(since)/(30*time.Second))+1, 3
			st.Down = st.ConsecutiveFailures >= st.FailAfter
			st.FailingSince, st.LastFailureAt = since, w.clock
		}
		out = append(out, st)
	}
	return out, nil
}

// countingAI 只数自动调查走到「问能不能调模型」这一步几次（过了各道门、真要查的才会问），一律答不能调
type countingAI struct {
	ai.AIService
	calls *atomic.Int32
}

func (c countingAI) RouteRole(context.Context, string) (*ai.RoleRoute, error) {
	c.calls.Add(1)
	return nil, fmt.Errorf("测试里不调模型")
}

func hostOf(i int) string { return fmt.Sprintf("app-%02d.example.com", i) }

func newRebootWorld(t *testing.T, start time.Time) *rebootWorld {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	w := &rebootWorld{t: t, db: db, clock: start, store: memory.NewMemoryStore(time.Hour, time.Hour), hostsDown: map[string]time.Time{}}
	now := func() time.Time { return w.clock }
	w.engine = core.NewEngine(core.EngineConfig{Store: w.store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, IncidentRepo: db.AIOpsIncident,
		Now: now, Expected: expected.Judges{expected.NewWindowJudge(db.MaintenanceWindows), expected.NewRolloutJudge(w.store, nil)}})
	notify := source.NewIncidentSource(w)
	w.engine.SubscribeTransitions(notify.OnTransition)
	investigate := investigation.NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, countingAI{calls: &w.aiCalls})
	investigate.EnableBackgroundTrigger(db.AIRoleBudget, time.UTC)
	investigate.SetLinks(w.engine)
	w.engine.SubscribeTransitions(investigate.OnIncidentTransition)
	if err := w.engine.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.engine.Stop(); investigate.Stop() })
	w.conds = alertcond.NewConditionService(db.AlertConditions, w.engine, w.store)
	w.conds.SetClockForTest(now)
	w.conds.SetProbes(w)
	w.conds.SetDetectors(w, w)
	w.conds.SetExpected(w.engine)
	return w
}

// snapshot 四个工作负载各一个 Pod；服务 portal 自己没有信号，只依赖 api 的 Pod；17 个对外域名各指向一个没有 Pod 的服务
func (w *rebootWorld) snapshot() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{ClusterID: rebootCluster, FetchedAt: w.clock, Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1", Ready: "True"}}}}
	one := int32(1)
	for _, name := range []string{"api", "cart", "pay", "web"} {
		snap.Deployments = append(snap.Deployments, cluster.Deployment{
			Summary: cluster.DeploymentSummary{Namespace: "shop", Name: name, Replicas: 1, Generation: 1},
			Spec:    cluster.DeploymentSpec{Replicas: &one, Strategy: &cluster.DeploymentStrategy{Type: "RollingUpdate"}},
			Status:  cluster.DeploymentStatus{ObservedGeneration: 1},
		})
		snap.ReplicaSets = append(snap.ReplicaSets, cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: name + "-7d", OwnerKind: "Deployment", OwnerName: name}, Replicas: 1})
		snap.Pods = append(snap.Pods, cluster.Pod{
			Summary:    cluster.PodSummary{Namespace: "shop", Name: name + "-7d-a", OwnerKind: "ReplicaSet", OwnerName: name + "-7d", NodeName: "node-1"},
			Status:     cluster.PodStatus{Phase: "Running"},
			Labels:     map[string]string{"app": name},
			Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: !w.podsDown}},
		})
	}
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "portal"}, Selector: map[string]string{"app": "api"}})
	for i := range 17 {
		backend := fmt.Sprintf("site-%02d", i)
		snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "sites", Name: backend}, Selector: map[string]string{"app": backend}})
		snap.Routes = append(snap.Routes, cluster.HostRoute{Host: hostOf(i), Backends: []string{"sites/" + backend}})
	}
	return snap
}

// until 每 30 秒一轮（快照评分一次、条件判一次），走到 end（含）
func (w *rebootWorld) until(end time.Time) {
	w.t.Helper()
	for !w.clock.After(end) {
		if err := w.store.SetSnapshot(rebootCluster, w.snapshot()); err != nil {
			w.t.Fatal(err)
		}
		w.engine.OnSnapshot(rebootCluster)
		w.conds.TickForTest()
		w.clock = w.clock.Add(30 * time.Second)
	}
}

func (w *rebootWorld) incidents() []*aiops.Incident {
	w.t.Helper()
	list, _, err := w.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{Limit: 100})
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// skippedAsExpected 时间线上写着「计划内的中断，没有自动调查」的有几起（调查的入口在后台处理，最多等几秒）
func (w *rebootWorld) skippedAsExpected(want int) int {
	w.t.Helper()
	n := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		n = 0
		for _, inc := range w.incidents() {
			detail, err := w.engine.GetIncidentDetail(context.Background(), inc.ID)
			if err != nil {
				w.t.Fatal(err)
			}
			for _, row := range detail.Timeline {
				var skip aiops.InvestigationSkip
				if row.EventType == aiops.TimelineInvestigationSkipped && json.Unmarshal([]byte(row.Detail), &skip) == nil && skip.Reason == aiops.InvestigationSkipExpected {
					n++
				}
			}
		}
		if n >= want {
			break
		}
	}
	return n
}

// 每周一 07:00 路由器重启，断几分钟：入口 17 起、工作负载 4 起、只有依赖传来的风险的服务 1 起，一条每周时段全部盖住。
// 时段里不通知、不自动调查、统计不变；结束时已恢复的 21 起关闭，还断着的 1 起转成正常故障、只通知一次
func TestWindow_WeeklyRouterReboot(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	seven := time.Date(2026, 1, 5, 7, 0, 0, 0, tokyo) // 周一
	for _, planned := range []bool{true, false} {     // false：对照，没有时段时照常是故障
		t.Run(fmt.Sprintf("有时段=%v", planned), func(t *testing.T) {
			w := newRebootWorld(t, seven.Add(-5*time.Minute))
			if planned {
				if err := w.db.MaintenanceWindows.Create(context.Background(), &database.MaintenanceWindow{Name: "每周重启路由器", Kind: database.MaintenanceWeekly,
					Weekdays: []time.Weekday{time.Monday}, StartTime: "07:00", DurationMinutes: 20, TimeZone: "Asia/Tokyo", Enabled: true, CreatedBy: "alice"}, 10); err != nil {
					t.Fatal(err)
				}
			}
			w.until(seven.Add(-30 * time.Second))
			if n := len(w.incidents()); n != 0 {
				t.Fatalf("重启之前没有事件，得到 %d 起", n)
			}
			w.podsDown = true
			w.until(seven.Add(2 * time.Minute))
			w.podsDown = false
			for i := range 17 {
				w.hostsDown[hostOf(i)] = seven.Add(136 * time.Second)
			}
			w.until(seven.Add(4 * time.Minute))
			w.hostsDown = map[string]time.Time{hostOf(16): seven.Add(136 * time.Second)} // 只有一个一直没回来
			w.until(seven.Add(20*time.Minute - 30*time.Second))

			list := w.incidents()
			bySource := map[string]int{}
			for _, inc := range list {
				if inc.IsExpected() != planned || (planned && (inc.Expected.Kind != aiops.ExpectedKindWindow || !inc.Expected.Until.Equal(seven.Add(20*time.Minute)))) {
					t.Errorf("%s 计划内 = %v：%+v", inc.Subject, inc.IsExpected(), inc.Expected)
				}
				if planned && (inc.RootIncidentID != "" || inc.CoGroup != nil) {
					t.Errorf("%s 不归并、不归组", inc.Subject)
				}
				bySource[inc.Source+"/"+inc.SubjectType]++
			}
			if len(list) != 22 || bySource["detector/ingress"] != 17 || bySource["detected/deployment"] != 4 || bySource["detected/service"] != 1 {
				t.Fatalf("一共开 22 起（入口 17、工作负载 4、服务 1），得到 %d 起 %v", len(list), bySource)
			}
			portal := list[slices.IndexFunc(list, func(inc *aiops.Incident) bool { return inc.SubjectType == "service" })]
			if detail, err := w.engine.GetIncidentDetail(context.Background(), portal.ID); err != nil || len(detail.Evidence) != 0 {
				t.Errorf("服务那一起自己没有信号：%+v %v", detail, err)
			}
			if !planned {
				for deadline := time.Now().Add(5 * time.Second); w.aiCalls.Load() == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				}
				if len(w.alerts) == 0 || w.aiCalls.Load() == 0 {
					t.Errorf("对照：没有时段时照常通知（%d 条）、照常自动调查（%d 次）", len(w.alerts), w.aiCalls.Load())
				}
				return
			}
			if len(w.alerts) != 0 {
				t.Errorf("时段里一条通知都不发，得到 %d 条：%+v", len(w.alerts), w.alerts[0])
			}
			if n := w.skippedAsExpected(22); n != 22 || w.aiCalls.Load() != 0 {
				t.Errorf("22 起都写明没有自动调查，得到 %d 起；真要查的 %d 次", n, w.aiCalls.Load())
			}
			if stats := w.engine.GetIncidentStats(context.Background(), rebootCluster, seven.Add(-time.Hour)); stats.TotalIncidents != 0 || stats.ActiveIncidents != 0 {
				t.Errorf("统计不变：%+v", stats)
			}

			w.until(seven.Add(30 * time.Minute))
			closed, failed := 0, []*aiops.Incident{}
			for _, inc := range w.incidents() {
				switch {
				case inc.IsExpected() && inc.State == aiops.StateStable && inc.CloseReason == aiops.CloseReasonRecovered:
					closed++
				case !inc.IsExpected():
					failed = append(failed, inc)
				default:
					t.Errorf("%s 既没关也没转：%s", inc.Subject, inc.State)
				}
			}
			if closed != 21 || len(failed) != 1 || !strings.HasSuffix(failed[0].Subject, "site-16") || failed[0].State != aiops.StateIncident {
				t.Fatalf("21 起关闭、1 起转成正常故障，得到关闭 %d、转 %d", closed, len(failed))
			}
			if len(w.alerts) != 1 || w.alerts[0].Kind != alert.KindFiring || w.alerts[0].Fingerprint != alert.IncidentFingerprint(failed[0].ID) ||
				!strings.Contains(w.alerts[0].Summary, "维护时段「每周重启路由器」") {
				t.Errorf("只通知一次、写明原来是计划内的：%+v", w.alerts)
			}
			if stats := w.engine.GetIncidentStats(context.Background(), rebootCluster, seven.Add(-time.Hour)); stats.TotalIncidents != 1 || stats.ActiveIncidents != 1 {
				t.Errorf("转过的从这时起算进统计：%+v", stats)
			}
		})
	}
}
