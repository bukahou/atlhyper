package investigation

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 触发时还没归并、等的期间归到了源头下：到点不做深度分析，时间线记一条 linked（带源头）；
// 对照：到点仍没归并的照做，源头那一起（别的归到它下面）照做
func TestAnalysisHold_LinkedWhileWaiting(t *testing.T) {
	const id = "inc-w"
	cases := []struct {
		name   string
		active map[string]string // 到点时的归并结果
		runs   bool
	}{
		{"等的期间归到源头下", map[string]string{id: "inc-root"}, false},
		{"到点仍没归并", map[string]string{}, true},
		{"它就是源头", map[string]string{"inc-other": id}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHoldHarness(t, id)
			active := map[string]string{}
			h.e.SetLinks(casefiletest.FakeLinks{Active: active})
			h.bt.processSync(triggerEvent{IncidentID: id, Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: casefiletest.HoldOpened})
			if len(h.due) != 1 {
				t.Fatalf("触发时还没归并，排一次到点的深度分析：%d", len(h.due))
			}
			for member, root := range c.active {
				active[member] = root
			}
			h.details[id] = casefiletest.HoldDetail(id, false, 120)
			h.fireDue(t)
			assertHeldAnalysis(t, h, id, c.runs, aiops.InvestigationSkip{Reason: aiops.InvestigationSkipLinked, RootIncidentID: "inc-root"})
		})
	}
}

// 等的期间归进了一组：不是代表的到点不做，记一条 grouped（带代表）；代表照做；
// 同一次发布的组里比代表更重的照触发时的规则单独做
func TestAnalysisHold_GroupedWhileWaiting(t *testing.T) {
	const id, rep = "inc-w", "inc-rep"
	cases := []struct {
		name string
		hold aiops.CoGroupHold
		runs bool
	}{
		{"不是代表", aiops.CoGroupHold{GroupID: rep, Kind: model.CoGroupKindSimultaneous}, false},
		{"是代表", aiops.CoGroupHold{GroupID: id, Representative: true, Kind: model.CoGroupKindSimultaneous}, true},
		{"同一次发布、比代表更重", aiops.CoGroupHold{GroupID: rep, Kind: model.CoGroupKindRelease}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHoldHarness(t, id)
			if err := h.db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: rep, ClusterID: "cluster-1", State: "warning", Severity: "medium",
				Subject: "shop/deployment/checkout", CoGroupID: rep, StartedAt: casefiletest.HoldOpened, CreatedAt: casefiletest.HoldOpened.Add(-20 * time.Second)}); err != nil {
				t.Fatal(err)
			}
			holds := fixedHolds{}
			h.e.SetCoGroups(holds)
			h.bt.processSync(triggerEvent{IncidentID: id, Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: casefiletest.HoldOpened})
			holds[id] = c.hold
			h.details[id] = casefiletest.HoldDetail(id, false, 120)
			h.fireDue(t)
			assertHeldAnalysis(t, h, id, c.runs, aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: rep})
		})
	}
}

// 深度分析本来就不会自动做的（手动模式），到点不为归并多记一条
func TestAnalysisHold_LinkedNotedOnlyWhenItWouldRun(t *testing.T) {
	const id = "inc-w"
	h := newHoldHarness(t, id)
	putBudget(t, h.db, analysisAuto("high", "manual"))
	active := map[string]string{}
	h.e.SetLinks(casefiletest.FakeLinks{Active: active})
	h.bt.processSync(triggerEvent{IncidentID: id, Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: casefiletest.HoldOpened})
	active[id] = "inc-root"
	h.details[id] = casefiletest.HoldDetail(id, false, 120)
	h.fireDue(t)
	if skips := skipDetailsOf(t, h.db, id); len(skips) != 0 {
		t.Fatalf("手动模式下不记：%+v", skips)
	}
}

// assertHeldAnalysis 到点那次：runs 为真时照做、不留痕；为假时没做、时间线恰好一条 want（只比原因与指向哪一起）
func assertHeldAnalysis(t *testing.T, h *holdHarness, id string, runs bool, want aiops.InvestigationSkip) {
	t.Helper()
	_, started := h.e.AnalysisStatus(id)
	if started != runs {
		t.Fatalf("到点做没做深度分析：%v，应为 %v", started, runs)
	}
	skips := skipDetailsOf(t, h.db, id)
	if runs {
		waitAnalysisDone(t, h.e, id)
		if len(skips) != 0 {
			t.Fatalf("照做的不记没有调查：%+v", skips)
		}
		return
	}
	if len(skips) != 1 || skips[0].Reason != want.Reason || skips[0].RootIncidentID != want.RootIncidentID || skips[0].GroupIncidentID != want.GroupIncidentID {
		t.Fatalf("记一条 %+v，得到 %+v", want, skips)
	}
}
