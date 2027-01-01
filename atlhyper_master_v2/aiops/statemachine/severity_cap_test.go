package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const capWorkload = "shop/deployment/checkout"

// servingRisk 工作负载主体的一轮风险，带这一轮采到的副本数（nil = 没采到）
func servingRisk(key string, rFinal float64, serving *aiops.WorkloadReplicas) *aiops.SubjectRisk {
	sr := subjectRisk(key, member("shop/pod/checkout-new", rFinal))
	sr.Serving = serving
	return sr
}

func replicas(desired, available, updated int) *aiops.WorkloadReplicas {
	return &aiops.WorkloadReplicas{Desired: desired, Available: available, Updated: updated}
}

// climb 开立 → 升级 → 风险一路升到 1.0：与「新版本起不来、是否在运行偏离基线」那一类同一个走法
func (f *fixture) climb(key string, serving *aiops.WorkloadReplicas) {
	f.hold(raisedHold, servingRisk(key, 0.3, serving))
	f.hold(escalatedHold, servingRisk(key, 0.67, serving))
	f.hold(5*time.Minute, servingRisk(key, 0.8, serving))
	f.hold(10*time.Minute, servingRisk(key, 1.0, serving))
}

func (f *fixture) severityOf(key string) string {
	f.t.Helper()
	entry := f.sm.GetEntry(testCluster, key)
	if entry == nil {
		f.t.Fatalf("主体 %s 没有条目", key)
	}
	return entry.Severity
}

// 可用 2/2、新版本起不来：风险到 100 也只到「高」，并记一次封顶（只记一次）
func TestSeverityCap_OldVersionServing(t *testing.T) {
	f := newFixture(t)
	f.climb(capWorkload, replicas(2, 2, 1))
	if got := f.severityOf(capWorkload); got != "high" {
		t.Fatalf("严重度 %s，want high", got)
	}
	if n := f.handler.count(aiops.TransitionSeverityCapped); n != 1 {
		t.Fatalf("封顶记了 %d 次，want 1", n)
	}
	var capped aiops.IncidentTransition
	for _, tr := range f.handler.transitions {
		if tr.Kind == aiops.TransitionSeverityCapped {
			capped = tr
		}
		if tr.Severity == "critical" {
			t.Fatalf("不该有任何一条变化带「严重」：%+v", tr)
		}
	}
	c := capped.SeverityCap
	if c == nil || c.Reason != aiops.SeverityCapOldVersionServing || c.RiskSeverity != "critical" || c.Ceiling != "high" || c.Available != 2 || c.Desired != 2 ||
		capped.IncidentID == "" || capped.Severity != "high" {
		t.Fatalf("封顶那一条：%+v %+v", capped, c)
	}
	f.hold(10*time.Minute, servingRisk(capWorkload, 1.0, replicas(2, 2, 1)))
	if n := f.handler.count(aiops.TransitionSeverityCapped); n != 1 {
		t.Fatalf("同一起又记了：%d", n)
	}
}

// 对照：可用不够、没采到时照旧到「严重」，不记封顶
func TestSeverityCap_NotServingReachesCritical(t *testing.T) {
	for name, serving := range map[string]*aiops.WorkloadReplicas{
		"可用 1/2":    replicas(2, 1, 1),
		"可用 0/2":    replicas(2, 0, 0),
		"没采到或沿用上一轮": nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.climb(capWorkload, serving)
			if got := f.severityOf(capWorkload); got != "critical" {
				t.Fatalf("严重度 %s，want critical", got)
			}
			if n := f.handler.count(aiops.TransitionSeverityCapped); n != 0 {
				t.Fatalf("不该记封顶：%d", n)
			}
		})
	}
}

// 对照：主体不是工作负载（服务、节点、入口）的不挂副本数，照旧到「严重」
func TestSeverityCap_OtherSubjectsUnchanged(t *testing.T) {
	for _, key := range []string{"shop/service/gateway", "_cluster/node/node-a", "shop/ingress/shop.example.com"} {
		f := newFixture(t)
		f.climb(key, nil)
		if got := f.severityOf(key); got != "critical" {
			t.Errorf("%s：严重度 %s，want critical", key, got)
		}
	}
}

// 封顶之前已经记成「严重」、还开着的事件（重启前升上去的）：不回头降，也不记封顶；可用不够之后照常
func TestSeverityCap_AlreadyCriticalKept(t *testing.T) {
	f := newFixture(t)
	f.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: testCluster, SubjectKey: capWorkload, CurrentState: aiops.StateIncident,
		IncidentID: "inc-old", ReachedIncident: true, Severity: "critical", PeakRisk: 1.0, LastEvaluatedAt: f.clock.Now().Unix()})
	f.hold(5*time.Minute, servingRisk(capWorkload, 1.0, replicas(2, 2, 1)))
	if got := f.severityOf(capWorkload); got != "critical" {
		t.Fatalf("已记下的严重度被改成 %s", got)
	}
	if n := len(f.handler.transitions); n != 0 {
		t.Fatalf("不该有变化：%v", f.handler.kinds())
	}
}

// 一开立风险就是 1.0：建事件那一条就是「高」，紧接着记封顶；恢复后另开的一起重新记
func TestSeverityCap_OnCreateAndNextIncident(t *testing.T) {
	f := newFixture(t)
	f.hold(raisedHold, servingRisk(capWorkload, 1.0, replicas(3, 3, 0)))
	kinds := f.handler.kinds()
	if len(kinds) < 2 || kinds[0] != aiops.TransitionCreated || kinds[1] != aiops.TransitionSeverityCapped {
		t.Fatalf("变化：%v", kinds)
	}
	if f.handler.transitions[0].Severity != "high" || f.handler.transitions[1].SeverityCap.Reason != aiops.SeverityCapOldVersionServing {
		t.Fatalf("建事件：%+v；封顶：%+v", f.handler.transitions[0], f.handler.transitions[1].SeverityCap)
	}
	first := f.handler.transitions[0].IncidentID

	closed := f.entryOf(capWorkload) // 前一起已关闭
	closed.IncidentID, closed.CurrentState = "", aiops.StateHealthy
	f.sm.RestoreEntry(closed)
	f.hold(raisedHold, servingRisk(capWorkload, 1.0, replicas(3, 3, 3)))
	if n := f.handler.count(aiops.TransitionSeverityCapped); n != 2 {
		t.Fatalf("另开的一起要重新记：%d", n)
	}
	last := f.handler.last(t)
	if last.IncidentID == first || last.SeverityCap.Reason != aiops.SeverityCapReplicasAvailable {
		t.Fatalf("后一起：%+v %+v", last, last.SeverityCap)
	}
}

func (f *fixture) entryOf(key string) *aiops.StateMachineEntry {
	f.t.Helper()
	entry := f.sm.GetEntry(testCluster, key)
	if entry == nil {
		f.t.Fatalf("主体 %s 没有条目", key)
	}
	return entry
}
