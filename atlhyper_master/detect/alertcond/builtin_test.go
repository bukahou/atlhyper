package alertcond

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
)

type fakeGate struct{ off map[model.DetectorKey]bool }

func (g *fakeGate) Enabled(key model.DetectorKey) bool { return !g.off[key] }

type fakeAgents struct {
	agents []agentmodel.AgentInfo
	err    error
}

func (f *fakeAgents) ListAgents() ([]agentmodel.AgentInfo, error) { return f.agents, f.err }

// builtinHarness 一个在线集群 c1，路由里有 shop.example.com（背后 shop/web），两项自带检测都开着
func builtinHarness(t *testing.T, st model.ProbeHostStatus) (*harness, *fakeProbes, *fakeGate) {
	h := newHarness(t)
	h.snaps.snap = routedSnap()
	probes := &fakeProbes{statuses: []model.ProbeHostStatus{st}}
	gate := &fakeGate{off: map[model.DetectorKey]bool{}}
	h.svc.SetProbes(probes)
	h.svc.SetDetectors(gate, &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}}})
	return h, probes, gate
}

func down(n int) model.ProbeHostStatus {
	return model.ProbeHostStatus{Host: shopHost, Known: true, Down: true, ConsecutiveFailures: n, FailAfter: 3}
}

func up() model.ProbeHostStatus { return model.ProbeHostStatus{Host: shopHost, Known: true} }

// probeRecover 打不开的事件每一次都打得开多久进入恢复观察
const probeRecover = time.Duration(model.ProbeRecoverSeconds) * time.Second

// 打不开：探测模块判了 Down 就开事件（不另等，与原来的告警同一个口径）、critical、来源是自带检测；
// 每一次都打得开满 ProbeRecoverSeconds 进入恢复观察、观察期满关闭；进度带着哪一项、哪个域名存进库
func TestBuiltin_UnreachableLifecycle(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	k := h.sink.kinds()
	if len(k) != 2 || k[0] != aiops.TransitionCreated || k[1] != aiops.TransitionEscalated {
		t.Fatalf("打不开就开事件并升级：%v", k)
	}
	tr := h.sink.transitions[1]
	if tr.Detector == nil || tr.Detector.Key != string(model.DetectorProbeUnreachable) || tr.Detector.Target != shopHost || tr.Detector.Value != 3 || tr.Condition != nil {
		t.Errorf("变化带自带检测、不带条件：%+v %+v", tr.Detector, tr.Condition)
	}
	if tr.Severity != severity.Critical || tr.SubjectKey != aiops.IngressEntityKey("shop/web") {
		t.Errorf("critical、主体是入口：%s %s", tr.Severity, tr.SubjectKey)
	}
	if r := h.sink.risks[1]; r == nil || len(r.Members) != 1 || r.Members[0].Signals[0].Metric != "probe.consecutive_failures" {
		t.Errorf("成员带探测的信号：%+v", r)
	}
	progress, err := h.db.AlertConditions.ListProgress(context.Background())
	if err != nil || len(progress) != 1 || progress[0].DetectorKey != string(model.DetectorProbeUnreachable) || progress[0].DetectorTarget != shopHost || progress[0].Phase != "firing" {
		t.Fatalf("进度存了哪一项、哪个域名：%+v %v", progress, err)
	}

	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(probeRecover)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted || h.sink.transitions[2].Detector == nil {
		t.Fatalf("每一次都打得开满时长进入恢复观察：%v", k)
	}
	h.advance(observation)
	if k := h.sink.kinds(); len(k) != 4 || k[3] != aiops.TransitionClosed {
		t.Fatalf("观察期满关闭：%v", k)
	}
	h.advance(30 * time.Second)
	if progress, _ := h.db.AlertConditions.ListProgress(context.Background()); len(progress) != 0 {
		t.Errorf("关闭后（还打得开）不留进度：%+v", progress)
	}
}

// 证书快到期：开事件、medium；证书没读到（握手失败等）时这一项没有读数
func TestBuiltin_CertExpiring(t *testing.T) {
	h, probes, _ := builtinHarness(t, model.ProbeHostStatus{Host: shopHost, Known: true})
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("都正常：%v", k)
	}
	probes.statuses = []model.ProbeHostStatus{{Host: shopHost, Known: true, CertKnown: true, CertExpiring: true, CertDaysLeft: 5}}
	h.advance(30 * time.Second)
	k := h.sink.kinds()
	if len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Fatalf("证书快到期开事件：%v", k)
	}
	if tr := h.sink.transitions[1]; tr.Severity != severity.Medium || tr.Detector == nil || tr.Detector.Key != string(model.DetectorCertExpiring) || tr.Detector.Value != 5 {
		t.Errorf("medium、带剩余天数：%+v %+v", tr.Severity, tr.Detector)
	}
	probes.statuses = []model.ProbeHostStatus{{Host: shopHost, Known: true}} // 这次没拿到证书
	h.advance(30 * time.Second)
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Errorf("证书没读到：不算恢复 %v", k)
	}
}

// 没有数据（探测状态读不到、这个域名没有结果、读不出快照）：计时断开，不算恢复
func TestBuiltin_NoDataHoldsState(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(4))
	h.advance(0)
	probes.statuses = []model.ProbeHostStatus{{Host: shopHost, Known: false}}
	h.advance(30 * time.Second)
	h.advance(10 * time.Minute)
	probes.statuses = nil
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Errorf("没有数据不进入恢复观察：%v", k)
	}
}

// 域名从路由删掉：按条件删了处理（回到线内 → 恢复观察 → 关闭）
func TestBuiltin_HostRemovedFromRoutes(t *testing.T) {
	h, _, _ := builtinHarness(t, down(5))
	h.advance(0)
	h.snaps.snap.Routes = nil
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("域名删了：进入恢复观察 %v", k)
	}
	h.advance(observation)
	if k := h.sink.kinds(); len(k) != 4 || k[3] != aiops.TransitionClosed {
		t.Errorf("观察期满关闭：%v", k)
	}
}

// 开关关着：不开新的；已开的照真实读数走（还打不开就不恢复），恢复观察中不再复发
func TestBuiltin_SwitchedOff(t *testing.T) {
	h, probes, gate := builtinHarness(t, down(3))
	gate.off[model.DetectorProbeUnreachable] = true
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("关着时不开新的：%v", k)
	}
	gate.off = map[model.DetectorKey]bool{}
	h.advance(30 * time.Second)
	gate.off[model.DetectorProbeUnreachable] = true
	h.advance(30 * time.Second)
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("已开的、还打不开：照常挂着 %v", k)
	}
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(probeRecover)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("打得开了照常恢复：%v", k)
	}
	probes.statuses = []model.ProbeHostStatus{down(9)}
	h.advance(30 * time.Second)
	h.advance(observation)
	if k := h.sink.kinds(); len(k) != 4 || k[3] != aiops.TransitionClosed {
		t.Errorf("关着时恢复观察中不复发、期满关闭：%v", k)
	}
}

// 离线集群的路由不开新的；读不到 Agent 列表时只接着判已有的
func TestBuiltin_OfflineClusterNotOpened(t *testing.T) {
	h, _, gate := builtinHarness(t, down(3))
	h.svc.SetDetectors(gate, &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOffline}}})
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("离线集群：%v", k)
	}
	h.svc.SetDetectors(gate, &fakeAgents{err: errors.New("boom")})
	h.advance(30 * time.Second)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Errorf("读不到 Agent 列表：%v", k)
	}
}

// 与用户的探测条件并存：谁先过线谁开事件，另一边并进去（时间线记是哪一项、哪个域名）
func TestBuiltin_MergesWithUserCondition(t *testing.T) {
	h, _, _ := builtinHarness(t, down(4))
	mine := probeInput("probe.consecutive_failures", model.ConditionOpAbove, 9) // 这一刻自己没过线：只有自带检测那一条过线
	mine.Severity = severity.Medium
	cond, err := h.svc.Create(context.Background(), mine, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-user", ClusterID: "c1", State: aiops.StateIncident, Subject: aiops.IngressEntityKey("shop/web"), Severity: severity.Medium,
		Source: database.IncidentSourceCondition, ConditionID: cond.ID, StartedAt: h.clock.Add(-time.Hour)}}
	h.advance(0)
	k := h.sink.kinds()
	if len(k) != 1 || k[0] != aiops.TransitionConditionMatched || h.sink.transitions[0].IncidentID != "inc-user" || h.sink.transitions[0].Detector == nil {
		t.Fatalf("用户条件先开：自带检测并进去 %v %+v", k, h.sink.transitions)
	}

	// 反过来：自带检测先开的那起，用户的探测条件并进去
	h2, _, _ := builtinHarness(t, down(4))
	h2.sink.open = []*aiops.Incident{{ID: "inc-det", ClusterID: "c1", State: aiops.StateIncident, Subject: aiops.IngressEntityKey("shop/web"),
		Source: database.IncidentSourceDetector, Detector: &aiops.IncidentDetector{Key: string(model.DetectorProbeUnreachable), Target: shopHost}, StartedAt: h2.clock}}
	h2.svc.SetDetectors(&fakeGate{off: map[model.DetectorKey]bool{model.DetectorProbeUnreachable: true, model.DetectorCertExpiring: true}}, &fakeAgents{})
	if _, err := h2.svc.Create(context.Background(), probeInput("probe.consecutive_failures", model.ConditionOpAbove, 3), "alice"); err != nil {
		t.Fatal(err)
	}
	h2.advance(0)
	if k := h2.sink.kinds(); len(k) != 1 || k[0] != aiops.TransitionConditionMatched || h2.sink.transitions[0].IncidentID != "inc-det" || h2.sink.transitions[0].Condition == nil {
		t.Fatalf("自带检测先开：用户条件并进去 %v", k)
	}
}

// 自带条件自己开的事件不算「同一对象的别的事件」：不会并进自己那起
func TestBuiltin_OwnIncidentNotMergeTarget(t *testing.T) {
	inc := &aiops.Incident{ClusterID: "c1", Detector: &aiops.IncidentDetector{Key: string(model.DetectorProbeUnreachable), Target: shopHost}}
	if ownerOf(inc) != builtinID(string(model.DetectorProbeUnreachable), "c1", shopHost) {
		t.Errorf("自带检测事件的归属：%s", ownerOf(inc))
	}
	if ownerOf(&aiops.Incident{ConditionID: "cond-1"}) != "cond-1" {
		t.Error("条件事件的归属")
	}
}

// 重启：按存的进度接着管；没存进度时按库里自带检测开的、没关闭的事件接着管
func TestBuiltin_Restore(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	incID := h.sink.transitions[0].IncidentID
	h.sink.open = []*aiops.Incident{{ID: incID, ClusterID: "c1", State: aiops.StateIncident, Subject: aiops.IngressEntityKey("shop/web"),
		Source: database.IncidentSourceDetector, Detector: &aiops.IncidentDetector{Key: string(model.DetectorProbeUnreachable), Target: shopHost}, StartedAt: h.clock}}

	restarted := NewConditionService(h.db.AlertConditions, h.sink, h.snaps)
	restarted.now = func() time.Time { return h.clock }
	restarted.SetProbes(probes)
	restarted.SetDetectors(&fakeGate{off: map[model.DetectorKey]bool{}}, &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}}})
	restarted.restore()
	h.svc = restarted
	h.advance(30 * time.Second)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("按进度接着管、不另开：%v", k)
	}
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(probeRecover)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted || h.sink.transitions[2].IncidentID != incID || h.sink.transitions[2].Detector == nil {
		t.Fatalf("接着管的那起进入恢复观察：%v", k)
	}

	// 没存进度（存之前停的机）：按库里的事件接
	if err := h.db.AlertConditions.ReplaceProgress(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	h.sink.open[0].State = aiops.StateIncident
	fresh := NewConditionService(h.db.AlertConditions, h.sink, h.snaps)
	fresh.now = func() time.Time { return h.clock }
	fresh.restore()
	st := fresh.states[builtinID(string(model.DetectorProbeUnreachable), "c1", shopHost)]
	if st == nil || st.incidentID != incID || st.detector == nil || st.detector.Target != shopHost {
		t.Errorf("按库里的事件接上：%+v", st)
	}
}

// 用户的探测条件带上「这个域名还有同类的自带检测」与它开没开；别的条件没有
func TestService_ProbeConditionOverlap(t *testing.T) {
	h, _, gate := builtinHarness(t, up())
	gate.off[model.DetectorCertExpiring] = true
	ctx := context.Background()
	c, err := h.svc.Create(ctx, probeInput("probe.consecutive_failures", model.ConditionOpAbove, 3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Overlap == nil || c.Overlap.Detector != model.DetectorProbeUnreachable || !c.Overlap.Enabled {
		t.Errorf("打不开条件：%+v", c.Overlap)
	}
	c, err = h.svc.Create(ctx, probeInput("probe.cert_days_left", model.ConditionOpBelow, 14), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Overlap == nil || c.Overlap.Detector != model.DetectorCertExpiring || c.Overlap.Enabled {
		t.Errorf("证书条件（自带检测关着）：%+v", c.Overlap)
	}
	if c, err = h.svc.Create(ctx, errorRateInput(0), "alice"); err != nil || c.Overlap != nil {
		t.Errorf("别的条件没有：%+v %v", c, err)
	}
}
