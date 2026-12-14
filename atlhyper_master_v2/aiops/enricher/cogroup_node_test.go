package enricher

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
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

// 节点组的上下文：写明哪台节点、这几起的对象都在它上面、请从节点本身找原因；组员（人点的调查）写代表是节点那一起
func TestDescribeCoGroup_Node(t *testing.T) {
	at := time.Date(2026, 12, 9, 9, 3, 34, 0, time.UTC)
	rows := nodeGroupRows(at, 3)
	got := describeCoGroup(rows[0], rows)
	for _, want := range []string{"节点 node-a", "不就绪或重启", "4 起", "Deployment ns-01/app-01", "这一起是代表", "节点本身", "按这台节点查变更"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if strings.Contains(got, "同一组副本") || strings.Contains(got, "同一时刻") || strings.Contains(got, "关键证据") {
		t.Errorf("不按别的种类写：\n%s", got)
	}
	if member := describeCoGroup(rows[1], rows); !strings.Contains(member, "代表是 inc-node") {
		t.Errorf("组员写代表是哪一起：\n%s", member)
	}
	skip := &aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: "inc-node", GroupSize: 4, GroupKind: "node"}
	if got := groupedSkipText(skip); got != "这一起的对象在节点不就绪或重启的那台节点上，与另外 3 起归成一组，只自动调查节点那一起（inc-node）" {
		t.Errorf("时间线给模型的一句：%q", got)
	}
}

// 一台节点重启（12-09 那一次的形状：节点那一起 + 38 起组员）：组员各记一条 grouped、不调模型；只有节点那一起调一次
func TestBackgroundTrigger_NodeGroupInvestigatedOnce(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rows := nodeGroupRows(now, 38)
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: rows[0], entities: makeTestEntities(), timeline: makeTestTimeline(), coGroup: rows}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e := NewEnricher(repo, &reportsByIncident{}, svc)
	holds := fixedHolds{"inc-node": {GroupID: "inc-node", Representative: true}}
	for _, row := range rows[1:] {
		holds[row.ID] = aiops.CoGroupHold{GroupID: "inc-node"}
	}
	e.SetCoGroups(holds)
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
	for _, row := range rows[1:] {
		bt.processSync(triggerEvent{IncidentID: row.ID, Severity: row.Severity, Trigger: TriggerIncidentCreated})
	}
	bt.processSync(triggerEvent{IncidentID: "inc-node", Severity: "high", Trigger: TriggerIncidentCreated})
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
