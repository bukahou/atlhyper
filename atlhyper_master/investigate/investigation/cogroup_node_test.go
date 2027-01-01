package investigation

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// nodeGroupRows 节点那一起 + 组员（规则都是这台节点的）
func nodeGroupRows(at time.Time, members int) []*database.AIOpsIncident {
	rule := cogroup.NodeRule("node-a")
	rows := []*database.AIOpsIncident{{ID: "inc-node", ClusterID: "c1", Subject: "_cluster/node/node-a", Source: database.IncidentSourceDetected,
		CreatedAt: at.Add(5 * time.Second), CoGroupID: "inc-node", CoGroupRule: rule, Severity: "high", State: "warning"}}
	for i := 1; i <= members; i++ {
		rows = append(rows, &database.AIOpsIncident{ID: fmt.Sprintf("inc-m%02d", i), ClusterID: "c1", Subject: fmt.Sprintf("ns-%02d/deployment/app-%02d", i, i),
			Source: database.IncidentSourceDetected, CreatedAt: at, CoGroupID: "inc-node", CoGroupRule: rule, Severity: "medium", State: "warning"})
	}
	return rows
}

// 一台节点重启（12-09 那一次的形状：节点那一起 + 38 起组员）：组员各记一条 grouped、不调模型；只有节点那一起调一次
func TestBackgroundTrigger_NodeGroupInvestigatedOnce(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rows := nodeGroupRows(now, 38)
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: rows[0], entities: makeTestEntities(), timeline: makeTestTimeline(), coGroup: rows}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, &reportsByIncident{}, svc)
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
