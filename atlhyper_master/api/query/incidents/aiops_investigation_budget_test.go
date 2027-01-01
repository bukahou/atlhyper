package incidents

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func addSkip(t *testing.T, db *database.DB, id string, at time.Time, skip aiops.InvestigationSkip) {
	t.Helper()
	detail, err := json.Marshal(skip)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AIOpsIncident.AddTimeline(context.Background(), &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at,
		EventType: aiops.TimelineInvestigationSkipped, Detail: string(detail)}); err != nil {
		t.Fatal(err)
	}
}

// 还没查过、自动调查因额度用完没有调用：调查结果带上是哪一项用完（时间线里最近那一条，重启后照样读得出）；
// 别的跳过原因不带；查出结论后不再带
func TestInvestigation_NoneCarriesBudgetSkip(t *testing.T) {
	db := openInvestigationDB(t)
	ctx := context.Background()
	createIncident(t, db, "inc-b")
	now := time.Now().UTC().Truncate(time.Second)
	addSkip(t, db, "inc-b", now.Add(-10*time.Minute), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: "inc-a", GroupSize: 2})

	got, err := restartedQuery(db).GetIncidentInvestigation(ctx, "inc-b", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationNone || got.BudgetSkip != nil {
		t.Fatalf("别的跳过原因不带：%+v", got)
	}

	resets := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	addSkip(t, db, "inc-b", now.Add(-5*time.Minute), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipBudget,
		Budget: &aiops.BudgetExhaustion{Role: "analysis", Period: budget.PeriodDaily, Limit: budget.LimitCalls, ResetsAt: resets}})
	got, err = restartedQuery(db).GetIncidentInvestigation(ctx, "inc-b", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationNone || got.BudgetSkip == nil || got.BudgetSkip.Role != "analysis" || got.BudgetSkip.Period != budget.PeriodDaily ||
		got.BudgetSkip.Limit != budget.LimitCalls || !got.BudgetSkip.ResetsAt.Equal(resets) {
		t.Fatalf("额度用完那一条：%+v", got.BudgetSkip)
	}

	createConclusion(t, db, "inc-b", now.Add(time.Second), "证书过期")
	got, err = restartedQuery(db).GetIncidentInvestigation(ctx, "inc-b", allowAllPerms)
	if err != nil || got.Status != model.InvestigationDone || got.BudgetSkip != nil {
		t.Fatalf("查出结论后不再带：%+v（%v）", got, err)
	}
}
