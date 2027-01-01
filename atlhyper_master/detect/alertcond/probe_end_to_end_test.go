package alertcond_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/probe"
)

const (
	probedCluster = "c1"
	probedHost    = "shop.example.com"
	probeEvery    = 30 * time.Second
)

// probedAgent 假的 Agent：每 30 秒打一次首页，按时刻给状态码（0 = 没有回应）；查询只答得出打过的那些
type probedAgent struct {
	since        time.Time // 从什么时候起在打
	answer       func(at time.Time) int
	scheme       string    // 用哪种方式打的；空 = 改版前的，只打 https
	certNotAfter time.Time // 回看期里见过的证书；零 = 没有
	openedBefore time.Time // 开始打之前的历史里，第一次打开成功的时刻；零 = 没有
	old          bool      // 旧版：不认得「历史里第一次打开成功」这个查询
}

func (a *probedAgent) attempt(at time.Time) probe.Attempt {
	out := probe.Attempt{At: at.UTC().Format(time.RFC3339), Path: "/", Scheme: a.scheme, StatusCode: a.answer(at)}
	if out.StatusCode == 0 {
		out.ErrorType = probe.ErrorConnect
	}
	return out
}

func (a *probedAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	var out any
	switch sub, _ := req.Params["sub_action"].(string); sub {
	case command.ProbesLatest:
		rows := []probe.HostLatest{{Host: probedHost}}
		for at := time.Now().Truncate(probeEvery); !at.Before(a.since) && len(rows[0].Attempts) < probe.MaxFailAfter; at = at.Add(-probeEvery) {
			rows[0].Attempts = append(rows[0].Attempts, a.attempt(at))
		}
		if !a.certNotAfter.IsZero() {
			rows[0].CertNotAfter = a.certNotAfter.UTC().Format(time.RFC3339)
			rows[0].CertNotAfterMin = rows[0].CertNotAfter
		}
		if len(rows[0].Attempts) == 0 {
			rows = nil
		}
		out = rows
	case command.ProbesFirstOpened:
		if a.old {
			return &command.Result{Success: false, Code: command.CodeInvalidParams, Error: "unknown sub_action"}, nil
		}
		rows := []probe.FirstOpened{}
		if !a.openedBefore.IsZero() {
			rows = append(rows, probe.FirstOpened{Host: probedHost, At: a.openedBefore.UTC().Format(time.RFC3339)})
		}
		out = rows
	case command.ProbesBars: // 以前有没有过回应：没有留着的历史
		out = []probe.HostBuckets{}
	default:
		return &command.Result{Success: false, Code: command.CodeInvalidParams, Error: "unexpected " + sub}, nil
	}
	b, err := json.Marshal(out)
	return &command.Result{Success: err == nil, Output: string(b)}, err
}

// probedWorld 刚装好、没有任何配置的集群，一个对外域名：真的探测服务、自带检测（按真的节奏自己判）、引擎与通知来源，
// 同一个 SQLite；只有快照与 Agent 的回答是假的。时钟是 synctest 的
type probedWorld struct {
	t      *testing.T
	db     *database.DB
	agent  *probedAgent
	store  datahub.Store
	engine aiops.Engine
	conds  *alertcond.Service
	probes *probes.Service
	alerts []alert.Alert // 交给通知管道的告警
}

func (w *probedWorld) Submit(a alert.Alert) bool { w.alerts = append(w.alerts, a); return true }
func (w *probedWorld) SubmitDeferred(build func(*database.NotifyPolicy) (alert.Alert, bool)) bool {
	policy, err := w.db.NotifyPolicy.Get(context.Background())
	if err != nil {
		w.t.Error(err)
		return false
	}
	if a, ok := build(policy); ok {
		w.alerts = append(w.alerts, a)
	}
	return true
}
func (w *probedWorld) Enabled(model.DetectorKey) bool { return true }
func (w *probedWorld) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: probedCluster, Status: agentmodel.StatusOnline}}, nil
}

func newProbedWorld(t *testing.T, agent *probedAgent) *probedWorld {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	w := &probedWorld{t: t, db: db, agent: agent}
	t.Cleanup(w.stop)
	w.start()
	return w
}

// start 一个主控进程（按 NewMaster 的接法接这几个模块）
func (w *probedWorld) start() {
	w.t.Helper()
	w.store = memory.NewMemoryStore(time.Hour, time.Hour)
	w.engine = core.NewEngine(core.EngineConfig{Store: w.store, GraphRepo: w.db.AIOpsGraph, BaselineRepo: w.db.AIOpsBaseline, IncidentRepo: w.db.AIOpsIncident})
	w.engine.SubscribeTransitions(source.NewIncidentSource(w).OnTransition)
	probeSvc := probes.NewProbeService(w.db.ProbeTarget, w.db.ProbeOpened, w.db.SLO, w.agent, w.store).WithReach(w.db.ProbeAnswered, w.db.ProbeOutside)
	w.probes = probeSvc
	w.engine.SetProbeFailures(probeSvc)
	w.conds = alertcond.NewConditionService(w.db.AlertConditions, w.engine, w.store)
	w.engine.SetConditionClearing(w.conds)
	w.conds.SetProbes(probeSvc)
	w.conds.SetExpected(w.engine)
	w.conds.SetDetectors(w, w)
	if err := w.engine.Start(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	w.report()
	if err := w.conds.Start(); err != nil {
		w.t.Fatal(err)
	}
}

func (w *probedWorld) stop() {
	w.conds.Stop()
	if err := w.engine.Stop(); err != nil {
		w.t.Error(err)
	}
}

// upgrade 换成新版：主控重启（内存里的都没了，库还在），Agent 认得新的查询
func (w *probedWorld) upgrade() {
	w.stop()
	w.agent.old, w.alerts = false, nil
	time.Sleep(time.Minute)
	w.start()
}

// report Agent 送来一份快照：域名背后的服务一切正常，只看从外面打不打得开
func (w *probedWorld) report() {
	one := int32(1)
	snap := &cluster.ClusterSnapshot{ClusterID: probedCluster, FetchedAt: time.Now(),
		Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1", Ready: "True"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 1, Generation: 1},
			Spec: cluster.DeploymentSpec{Replicas: &one}, Status: cluster.DeploymentStatus{ObservedGeneration: 1}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}, Replicas: 1}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-0", OwnerKind: "ReplicaSet", OwnerName: "checkout-7d", NodeName: "node-1"}, Status: cluster.PodStatus{Phase: "Running"},
			Labels: map[string]string{"app": "checkout"}, Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Routes:   []cluster.HostRoute{{Host: probedHost, Backends: []string{"shop/checkout"}}},
	}
	if err := w.store.SetSnapshot(probedCluster, snap); err != nil {
		w.t.Fatal(err)
	}
	w.engine.OnSnapshot(probedCluster)
}

// run 走过这么久：每 30 秒来一份快照，检测按自己的节奏判
func (w *probedWorld) run(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
		time.Sleep(probeEvery)
		synctest.Wait()
		w.report()
	}
}

func (w *probedWorld) incidents() []*aiops.Incident {
	w.t.Helper()
	list, _, err := w.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{Limit: 100})
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// told 发出去的是哪几种，按先后
func (w *probedWorld) told() string {
	kinds := make([]string, 0, len(w.alerts))
	for _, a := range w.alerts {
		kinds = append(kinds, string(a.Kind))
	}
	return strings.Join(kinds, " ")
}

// unreachable 只有一起、由「从外面打不开」开的、严重的事件，还没恢复
func (w *probedWorld) unreachable() *aiops.Incident {
	w.t.Helper()
	list := w.incidents()
	if len(list) != 1 || list[0].Detector == nil || list[0].Detector.Key != string(model.DetectorProbeUnreachable) || list[0].Detector.Target != probedHost ||
		list[0].Severity != "critical" || list[0].State != aiops.StateIncident {
		w.t.Fatalf("应有一起「从外面打不开」：%+v", list)
	}
	return list[0]
}

func always(code int) func(time.Time) int { return func(time.Time) int { return code } }

// 没人填过检查地址的入口，从探测结果一直走到事件与通知：只有「有回应、从来没打开成功过」的不开，其余照旧开
func TestProbeToIncident_Unconfigured(t *testing.T) {
	for _, c := range []struct {
		name  string
		agent probedAgent
		opens bool
	}{
		{"从来没打开成功过、首页回 404", probedAgent{answer: always(404)}, false},
		{"从来没打开成功过、首页要登录", probedAgent{answer: always(401)}, false},
		{"以前打开成功过、现在 404", probedAgent{answer: always(404), openedBefore: time.Date(1999, 12, 30, 0, 0, 0, 0, time.UTC)}, true},
		{"从里面从来没有过回应、连不上", probedAgent{answer: always(0)}, false}, // 路由器不支持从里面绕回来就是这样
		{"以前打开成功过、现在连不上", probedAgent{answer: always(0), openedBefore: time.Date(1999, 12, 30, 0, 0, 0, 0, time.UTC)}, true},
		{"从来没打开成功过、回 503", probedAgent{answer: always(503)}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c.agent.since = time.Now()
				w := newProbedWorld(t, &c.agent)
				w.run(30 * time.Minute)
				if c.opens {
					w.unreachable()
				} else if list := w.incidents(); len(list) != 0 {
					t.Fatalf("不该开事件：%+v", list[0])
				}
				if want := map[bool]string{true: "firing", false: ""}[c.opens]; w.told() != want {
					t.Errorf("通知 %q，应为 %q", w.told(), want)
				}
			})
		})
	}
}

// 装好后打开成功过几次、后来变 404 的：靠自己看到的那几次记住，照旧开；修好后自己恢复
func TestProbeToIncident_OpenedThenGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		w := newProbedWorld(t, &probedAgent{since: start, answer: func(at time.Time) int {
			if from := at.Sub(start); from >= time.Hour && from < 2*time.Hour {
				return 404
			}
			return 200
		}})
		w.run(59 * time.Minute)
		if list := w.incidents(); len(list) != 0 {
			t.Fatalf("还打得开：%+v", list[0])
		}
		w.run(30 * time.Minute)
		w.unreachable()
		w.run(time.Hour)
		if list := w.incidents(); len(list) != 1 || list[0].State != aiops.StateRecovery || w.told() != "firing resolved" {
			t.Fatalf("修好后进入恢复观察：%+v 通知 %q", list[0], w.told())
		}
	})
}

// 升级前误开的（首页一直回 404，旧规则算打不开）：升级后自己恢复，只发一次恢复，不再开、不再报
func TestProbeToIncident_OpenedByOldRuleRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newProbedWorld(t, &probedAgent{since: time.Now(), answer: always(404), old: true})
		w.run(30 * time.Minute)
		opened := w.unreachable()
		if w.told() != "firing" {
			t.Fatalf("旧规则下的通知：%q", w.told())
		}

		w.upgrade()
		w.run(30 * time.Minute)
		if list := w.incidents(); len(list) != 1 || list[0].ID != opened.ID || list[0].State != aiops.StateRecovery || w.told() != "resolved" {
			t.Fatalf("升级后进入恢复观察、只发一次恢复：%+v 通知 %q", list[0], w.told())
		}
		w.run(3 * time.Hour)
		if list := w.incidents(); len(list) != 1 || list[0].State != aiops.StateRecovery || w.told() != "resolved" {
			t.Fatalf("之后不复发、不另开、不再通知：%+v 通知 %q", list, w.told())
		}
	})
}

// 只开了 80 端口的入口：打得开就什么都不开（443 上那张快到期的默认证书也不算）；没有回应时照旧开
func TestProbeToIncident_PlainHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		w := newProbedWorld(t, &probedAgent{since: start, scheme: probe.SchemeHTTP, certNotAfter: start.Add(48 * time.Hour), answer: func(at time.Time) int {
			if at.Sub(start) >= time.Hour {
				return 0
			}
			return 200
		}})
		w.run(59 * time.Minute)
		if list := w.incidents(); len(list) != 0 {
			t.Fatalf("打得开就不该开：%+v", list[0])
		}
		w.run(30 * time.Minute)
		w.unreachable()
	})
}
