package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 有一份报告没写原因（列允许为 NULL）时照样读得出：事件列表与总览一次读完各起的结论，不能因为这一行整个读不出来
func TestAIReport_LatestFindingsWithNullCause(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"inc-1", "inc-2"} {
		if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: id, ClusterID: "c1", Role: "analysis", RootCauseAnalysis: "慢查询", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Conn.ExecContext(ctx, `UPDATE ai_reports SET root_cause_analysis = NULL WHERE incident_id = 'inc-1'`); err != nil {
		t.Fatal(err)
	}
	got, err := db.AIReport.LatestFindings(ctx, "c1")
	if err != nil || len(got) != 2 || got["inc-1"].RootCauseAnalysis != "" || got["inc-2"].RootCauseAnalysis != "慢查询" {
		t.Fatalf("两起都要读得出：%+v %v", got, err)
	}
}
