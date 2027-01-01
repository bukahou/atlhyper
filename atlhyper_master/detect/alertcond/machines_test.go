package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	agentmodel "AtlHyper/model_v3/agent"
)

type fakeMachines struct {
	silent   []aiops.MachineSilence
	troubles fakeTroubles
}

func (f *fakeMachines) MachineTroubles() aiops.MachineTroubles { return &f.troubles }

// fakeTroubles 之前有、现在没有了的那件怎样：over 说为什么，blind 为真时说不出
type fakeTroubles struct {
	now   []aiops.MachineTrouble
	over  string
	blind bool
}

func (f *fakeTroubles) All() []aiops.MachineTrouble                { return f.now }
func (f *fakeTroubles) Over(string, string, string) (string, bool) { return f.over, !f.blind }

func (f *fakeMachines) SilentMachines() []aiops.MachineSilence { return f.silent }

func silentNow(lead string, since time.Time, names ...string) aiops.MachineSilence {
	return aiops.MachineSilence{ClusterID: "c1", Lead: lead, SilentMachines: aiops.SilentMachines{Since: since, LastSeenAt: since}.Named(names)}
}

func machineHarness(t *testing.T) (*harness, *fakeMachines, *fakeGate) {
	h := newHarness(t)
	source, gate := &fakeMachines{}, &fakeGate{off: map[model.DetectorKey]bool{}}
	h.svc.SetDetectors(gate, &fakeAgents{agents: []agentmodel.AgentInfo{}})
	h.svc.SetMachines(source)
	return h, source, gate
}

// 没有声音了：马上开事件，高，主体是那台机器（不是节点），从停下来的时刻算起；又有数据一分钟后写恢复，说得出一共多久
func TestMachineSilent_Lifecycle(t *testing.T) {
	h, source, _ := machineHarness(t)
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("都有声音：%v", k)
	}
	since := h.clock.Add(-5 * time.Minute)
	source.silent = []aiops.MachineSilence{silentNow("backup-01", since, "backup-01")}
	h.advance(30 * time.Second)
	k := h.sink.kinds()
	if len(k) != 2 || k[0] != aiops.TransitionCreated || k[1] != aiops.TransitionEscalated {
		t.Fatalf("要开事件并升级：%v", k)
	}
	tr := h.sink.transitions[1]
	if tr.Severity != severity.High || tr.SubjectKey != "_cluster/machine/backup-01" || tr.Detector == nil || tr.Detector.Silent == nil || tr.Detector.Silent.Count != 1 || !tr.EpisodeStartedAt.Equal(since) {
		t.Errorf("变化 %+v，检测 %+v", tr, tr.Detector)
	}
	if r := h.sink.risks[1]; r == nil || r.Members[0].EntityType != aiops.EntityMachine || aiops.SeverityFromRisk(r.RFinal) != severity.High {
		t.Errorf("成员 %+v", r)
	}
	h.advance(time.Hour)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Errorf("一直没有声音不再多说：%v", k)
	}
	source.silent = nil
	h.advance(30 * time.Second)
	back := h.clock
	h.advance(machineBackHold)
	k = h.sink.kinds()
	if len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("又有数据了：%v", k)
	}
	if tr := h.sink.transitions[2]; tr.Detector == nil || tr.Detector.Target != "backup-01" || !tr.ClearedAt.Equal(back) || !tr.EpisodeStartedAt.Equal(since) {
		t.Errorf("恢复的那一次 %+v", tr)
	}
	h.advance(observation)
	if k := h.sink.kinds(); len(k) != 4 || k[3] != aiops.TransitionClosed {
		t.Errorf("观察期满关闭：%v", k)
	}
}

// 几台一起的只有一起事件；领头的先回来、别的还没有，不算恢复；这时的几台写现在的
func TestMachineSilent_TogetherIsOneIncident(t *testing.T) {
	h, source, _ := machineHarness(t)
	since := h.clock.Add(-5 * time.Minute)
	source.silent = []aiops.MachineSilence{silentNow("a", since, "a", "b", "c", "d", "e")}
	h.advance(0)
	if d := h.sink.transitions[1].Detector; len(h.sink.kinds()) != 2 || d.Silent.Count != 5 || len(d.Silent.Names) != 3 || d.Value != 5 {
		t.Fatalf("五台一起：%v %+v", h.sink.kinds(), d.Silent)
	}
	source.silent = []aiops.MachineSilence{silentNow("a", since, "e")}
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Errorf("还有一台没回来：%v", k)
	}
}

// 关着时不开新的，已经开了的照走完；主控重启之后接着管
func TestMachineSilent_SwitchAndRestart(t *testing.T) {
	h, source, gate := machineHarness(t)
	gate.off[model.DetectorMachineSilent] = true
	source.silent = []aiops.MachineSilence{silentNow("a", h.clock.Add(-5*time.Minute), "a")}
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("关着：%v", k)
	}
	gate.off[model.DetectorMachineSilent] = false
	h.advance(30 * time.Second)
	gate.off[model.DetectorMachineSilent] = true
	progress, err := h.db.AlertConditions.ListProgress(context.Background())
	if err != nil || len(progress) != 1 || progress[0].DetectorKey != aiops.DetectorMachineSilent || progress[0].DetectorTarget != "a" {
		t.Fatalf("进度 %+v %v", progress, err)
	}
	source.silent = nil
	h.advance(30 * time.Second)
	h.advance(machineBackHold)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Errorf("关了之后，已经开了的照样写恢复：%v", k)
	}
}
