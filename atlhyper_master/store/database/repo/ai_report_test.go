package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 分析报告写入发起人与说明，按事件读回（新的在前）
func TestAIReport_RequesterAndNoteRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for i, r := range []*database.AIReport{
		{IncidentID: "inc-1", ClusterID: "c1", Role: "analysis", Trigger: "auto_escalation", CreatedAt: at},
		{IncidentID: "inc-1", ClusterID: "c1", Role: "analysis", Trigger: "manual", RequestedBy: "alice", Note: "这是测试对象，dd 是故意的", CreatedAt: at.Add(time.Minute)},
	} {
		if err := db.AIReport.Create(ctx, r); err != nil {
			t.Fatalf("第 %d 份：%v", i, err)
		}
	}
	got, err := db.AIReport.ListByIncident(ctx, "inc-1")
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].RequestedBy != "alice" || got[0].Note != "这是测试对象，dd 是故意的" || got[1].RequestedBy != "" || got[1].Note != "" {
		t.Errorf("读回：%+v / %+v", got[0], got[1])
	}
}

// 报告记下调查时事件的严重度与成员数，按事件读回
func TestAIReport_IncidentShapeRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: "inc-1", ClusterID: "c1", Role: "background", Trigger: "state_escalated",
		IncidentSeverity: "critical", IncidentMembers: 4, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	got, err := db.AIReport.ListByIncident(ctx, "inc-1")
	if err != nil || len(got) != 1 || got[0].IncidentSeverity != "critical" || got[0].IncidentMembers != 4 {
		t.Fatalf("读回：%+v %v", got, err)
	}
}
