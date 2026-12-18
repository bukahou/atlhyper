package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 事件恢复 / 关闭后，之前写的结论标明建议的时效（哪种、从什么时候起）；还在异常中的照常。以前存的结论与建议照样读出来
func TestGetIncidentInvestigation_AdviceStatus(t *testing.T) {
	written := time.Date(2026, 12, 8, 2, 20, 0, 0, time.UTC)
	recoveredAt := written.Add(9 * time.Minute)
	list := []*database.AIReport{{ID: 7, Role: "analysis", Trigger: "auto", CreatedAt: written,
		Findings:  `{"summary":"s","rootCause":{"statement":"换版时只有一个实例"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.7}`,
		Proposals: `[{"title":"缩短启动时间","rationale":"r"}]`}}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", State: aiops.StateIncident, StartedAt: written.Add(-5 * time.Minute),
		IncidentEpisodes: aiops.IncidentEpisodes{RoundStartedAt: written.Add(-5 * time.Minute)}}}
	q := &AIOpsQuery{aiReportRepo: reportsOf{list: list}, aiopsEngine: groupEngine{detail: detail}}
	read := func() *model.IncidentInvestigation {
		t.Helper()
		got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
		if err != nil {
			t.Fatal(err)
		}
		if got.Findings.RootCause.Statement != "换版时只有一个实例" || len(got.Proposals) != 1 || got.Proposals[0].Title != "缩短启动时间" {
			t.Fatalf("以前存的结论与建议照样读出来：%+v %+v", got.Findings.RootCause, got.Proposals)
		}
		return got
	}

	if got := read(); got.AdviceStatus != model.AdviceCurrent || got.AdviceChangedAt != "" {
		t.Errorf("还在异常中照常：%q %q", got.AdviceStatus, got.AdviceChangedAt)
	}

	detail.State = aiops.StateRecovery
	detail.Timeline = []*aiops.IncidentTimeline{{Timestamp: recoveredAt, EventType: aiops.TimelineRecoveryStarted}}
	if got := read(); got.AdviceStatus != model.AdviceRecovered || got.AdviceChangedAt != "2026-12-08T02:29:00Z" {
		t.Errorf("恢复之后：%q %q", got.AdviceStatus, got.AdviceChangedAt)
	}

	resolved := recoveredAt.Add(48 * time.Hour)
	detail.State, detail.ResolvedAt = aiops.StateStable, &resolved
	if got := read(); got.AdviceStatus != model.AdviceClosed || got.AdviceChangedAt != "2026-12-08T02:29:00Z" {
		t.Errorf("关闭之后（从进入恢复观察算）：%q %q", got.AdviceStatus, got.AdviceChangedAt)
	}

	// 没有结论时为空串
	q.aiReportRepo = reportsOf{}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.AdviceStatus != "" {
		t.Errorf("没有结论时不给：%q", got.AdviceStatus)
	}
}
