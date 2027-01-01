package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var releaseRule = cogroup.ReleaseRule(aiops.SyncedRelease{Origin: "argocd", App: "shop", Revision: "abc1234"})

func releaseIncident(id, name, group string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "high", Source: database.IncidentSourceDetected,
		Subject: "shop/deployment/" + name, RootCause: "shop/deployment/" + name, CoGroupID: group, CoGroupRule: releaseRule, StartedAt: at, CreatedAt: at}
}

// 同一次发布的 7 起：只有代表过得了归组这一关（开立与升级两种触发都是），其余 6 起不调模型、各在时间线记一条（写成同一次发布）
func TestReleaseGroup_OnlyRepresentativeInvestigated(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	at := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	ids := []string{}
	for i, name := range []string{"svc-1", "svc-2", "svc-3", "svc-4", "svc-5", "svc-6", "svc-7"} {
		inc := releaseIncident("inc-"+name, name, "", at.Add(time.Duration(i)*10*time.Second))
		if err := db.AIOpsIncident.CreateIncident(t.Context(), inc); err != nil {
			t.Fatal(err)
		}
		if err := db.AIOpsIncident.SetCoGroupRule(t.Context(), inc.ID, releaseRule); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, inc.ID)
	}
	if err := db.AIOpsIncident.SetCoGroup(t.Context(), "inc-svc-1", ids); err != nil {
		t.Fatal(err)
	}
	holds := fixedHolds{"inc-svc-1": {GroupID: "inc-svc-1", Representative: true, Kind: model.CoGroupKindRelease}}
	for _, id := range ids[1:] {
		holds[id] = aiops.CoGroupHold{GroupID: "inc-svc-1", Kind: model.CoGroupKindRelease}
	}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	e.SetCoGroups(holds)
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	if wait, grouped := e.coGroupGate(triggerEvent{IncidentID: "inc-svc-1", Severity: "high", Trigger: aiops.TriggerStateEscalated}); grouped != "" || wait > 0 {
		t.Fatalf("代表照常调查：wait=%v grouped=%q", wait, grouped)
	}
	for _, id := range ids[1:] {
		bt.processSync(triggerEvent{IncidentID: id, Severity: "high", Trigger: aiops.TriggerIncidentCreated})
		bt.processSync(triggerEvent{IncidentID: id, Severity: "high", Trigger: aiops.TriggerStateEscalated})
	}
	if svc.callCount.Load() != 0 {
		t.Fatalf("组员不调模型（调了 %d 次）", svc.callCount.Load())
	}
	for _, id := range ids[1:] {
		timeline, err := db.AIOpsIncident.GetTimeline(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		notes := 0
		for _, row := range timeline {
			if row.EventType == aiops.TimelineInvestigationSkipped {
				notes++
				if got := casefile.TimelineText(row); !strings.Contains(got, "另外 6 起是同一次发布带出的") || !strings.Contains(got, "inc-svc-1") {
					t.Errorf("%s 时间线写法：%q", id, got)
				}
			}
		}
		if notes != 1 {
			t.Errorf("%s 开立与升级只记一条：%d", id, notes)
		}
	}
	ev, err := e.sources.AssembleIncidentContext(t.Context(), "inc-svc-1")
	if err != nil {
		t.Fatal(err)
	}
	got := ev.PromptContext(0).CoGroup
	for _, want := range []string{"同一次发布（同步应用 shop，提交 abc1234）", "7 个工作负载", "这一起是代表", "这次发布改了什么"} {
		if !strings.Contains(got, want) {
			t.Errorf("代表的上下文缺「%s」：\n%s", want, got)
		}
	}
}

// 代表已经不在进行、或组员比代表更重：这一起单独自动调查；副本组照旧（组员一律不查）
func TestReleaseGroup_MemberAloneWhenRepresentativeEndedOrHeavier(t *testing.T) {
	ctx := context.Background()
	db := casefiletest.OpenResumeDB(t)
	at := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	rep := releaseIncident("inc-1", "svc-1", "", at)
	rep.Severity = "medium"
	member := releaseIncident("inc-2", "svc-2", "", at.Add(10*time.Second))
	for _, inc := range []*database.AIOpsIncident{rep, member} {
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, newMockAIService("{}"))
	e.SetCoGroups(fixedHolds{"inc-2": {GroupID: "inc-1", Kind: model.CoGroupKindRelease}, "inc-3": {GroupID: "inc-1", Kind: model.CoGroupKindReplicas}})

	if _, grouped := e.coGroupGate(triggerEvent{IncidentID: "inc-2", Severity: "medium"}); grouped != "inc-1" {
		t.Errorf("与代表一样重、代表还在进行：照组里的规则不查（%q）", grouped)
	}
	if _, grouped := e.coGroupGate(triggerEvent{IncidentID: "inc-2", Severity: "high"}); grouped != "" {
		t.Errorf("比代表更重：单独查（%q）", grouped)
	}
	if err := db.AIOpsIncident.UpdateState(ctx, "inc-1", string(aiops.StateRecovery)); err != nil {
		t.Fatal(err)
	}
	if _, grouped := e.coGroupGate(triggerEvent{IncidentID: "inc-2", Severity: "medium"}); grouped != "" {
		t.Errorf("代表已在恢复观察：单独查（%q）", grouped)
	}
	if _, grouped := e.coGroupGate(triggerEvent{IncidentID: "inc-3", Severity: "critical"}); grouped != "inc-1" {
		t.Errorf("副本组照旧：组员一律不查（%q）", grouped)
	}
}
