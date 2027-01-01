package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type groupEngine struct {
	aiops.Engine
	detail *aiops.IncidentDetail
	err    error
}

func (g groupEngine) GetIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return g.detail, g.err
}

func (g groupEngine) IncidentRecordedRecovery(context.Context, string) *aiops.RecordedRecovery {
	return nil
}

// 代表的结论之后又有组员加入（没有自动重查、或重查没做成）：调查结果写之后加入了几起，页面标「可能过时」；
// 结论比组员都新、或这一起不是代表时为 0
func TestGetIncidentInvestigation_GroupJoinedAfter(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 20, 0, 0, time.UTC)
	list := []*database.AIReport{{ID: 7, Role: "analysis", Trigger: "manual", CreatedAt: at,
		Findings: `{"summary":"s","rootCause":{"statement":"未确定"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.7}`, Proposals: "[]"}}
	group := &aiops.IncidentCoGroup{ID: "inc-1", Representative: true, Kind: model.CoGroupKindReplicas, Size: 3,
		OpenedAt: map[string]time.Time{"inc-1": at.Add(-7 * time.Minute), "inc-2": at.Add(time.Minute), "inc-3": at.Add(3 * time.Minute)}}
	q := &AIOpsQuery{aiReportRepo: reportsOf{list: list}, aiopsEngine: groupEngine{detail: &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", CoGroup: group}}}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.GroupJoinedAfter != 2 {
		t.Errorf("结论之后加入了 2 起：%d", got.GroupJoinedAfter)
	}

	group.OpenedAt = map[string]time.Time{"inc-1": at.Add(-7 * time.Minute), "inc-2": at.Add(-time.Minute)}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.GroupJoinedAfter != 0 {
		t.Errorf("结论比组员都新：%d", got.GroupJoinedAfter)
	}
	group.Representative = false
	group.OpenedAt["inc-3"] = at.Add(5 * time.Minute)
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.GroupJoinedAfter != 0 {
		t.Errorf("不是代表时不算：%d", got.GroupJoinedAfter)
	}
}
