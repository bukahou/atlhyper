package investigation

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/cluster"
)

// 一台节点重启（12-09 那一次的形状：节点那一起 + 38 起组员）：组员各记一条 grouped、不调模型；只有节点那一起调一次
func TestBackgroundTrigger_NodeGroupInvestigatedOnce(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rows := casefiletest.NodeGroupRows(now, 38)
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: rows[0], Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline(), CoGroup: rows}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.ReportsByIncident{}}, svc)
	holds := fixedHolds{"inc-node": {GroupID: "inc-node", Representative: true}}
	for _, row := range rows[1:] {
		holds[row.ID] = aiops.CoGroupHold{GroupID: "inc-node"}
	}
	e.SetCoGroups(holds)
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
	for _, row := range rows[1:] {
		bt.processSync(triggerEvent{IncidentID: row.ID, Severity: row.Severity, Trigger: aiops.TriggerIncidentCreated})
	}
	bt.processSync(triggerEvent{IncidentID: "inc-node", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if svc.callCount.Load() != 1 {
		t.Fatalf("只调查节点那一起：调了 %d 次", svc.callCount.Load())
	}
	skips := 0
	for _, a := range repo.added {
		var d aiops.InvestigationSkip
		if a.EventType == aiops.TimelineInvestigationSkipped && json.Unmarshal([]byte(a.Detail), &d) == nil && d.Reason == aiops.InvestigationSkipGrouped &&
			d.GroupIncidentID == "inc-node" && d.GroupSize == 39 && d.GroupKind == "node" {
			skips++
		}
	}
	if skips != 38 {
		t.Errorf("38 起组员各记一条 grouped：%d", skips)
	}
	_ = cluster.ClusterSnapshot{}
}
