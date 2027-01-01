package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model_v3/agent"
)

// restartBuiltin 重启：同一个库与事件，新的服务实例接上自带检测并恢复进度（时钟拨到 at）
func (h *harness) restartBuiltin(at time.Time, probes *fakeProbes) {
	h.clock = at
	h.svc = NewConditionService(h.db.AlertConditions, h.sink, h.snaps)
	h.svc.now = func() time.Time { return h.clock }
	h.svc.SetProbes(probes)
	h.svc.SetDetectors(&fakeGate{off: map[model.DetectorKey]bool{}}, &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}}})
	h.svc.restore()
}

// 自带检测开的事件进入恢复观察后，每小时发布一次（每次停机 2 分钟）：观察期从进入恢复观察的时刻接着算，
// 满 48 小时关闭，不从某次重启重新数
func TestBuiltin_RecoveryClosesAcrossHourlyRestarts(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	incID := h.sink.transitions[0].IncidentID
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(probeRecover)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("进入恢复观察：%v", k)
	}
	recoveredAt := h.clock
	h.sink.open = []*aiops.Incident{{ID: incID, ClusterID: "c1", State: aiops.StateRecovery, Subject: aiops.IngressEntityKey("shop/web"),
		Source: "detector", Detector: &aiops.IncidentDetector{Key: string(model.DetectorProbeUnreachable), Target: shopHost}, StartedAt: recoveredAt.Add(-probeRecover)}}
	h.sink.recoveryStarted = map[string]time.Time{incID: recoveredAt}

	for h.clock.Add(time.Hour).Before(recoveredAt.Add(observation)) {
		h.advance(time.Hour - 2*time.Minute) // 停机前最后一轮
		h.restartBuiltin(h.clock.Add(2*time.Minute), probes)
		h.advance(0)
	}
	if k := h.sink.kinds(); len(k) != 3 {
		t.Fatalf("观察期内不关闭、不另开：%v", k)
	}
	h.advance(recoveredAt.Add(observation).Sub(h.clock) - time.Second)
	if k := h.sink.kinds(); len(k) != 3 {
		t.Fatalf("差 1 秒没满 48 小时：%v", k)
	}
	h.advance(time.Second)
	if k := h.sink.kinds(); len(k) != 4 || k[3] != aiops.TransitionClosed || h.sink.transitions[3].IncidentID != incID {
		t.Fatalf("从进入恢复观察起满 48 小时关闭：%v", k)
	}
}
