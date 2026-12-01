package repo_test

import (
	"context"
	"testing"
	"time"
)

// 同一分钟重复写入覆盖；按集群与起点筛、按时间升序；清理只删更早的
func TestAIOpsRiskHistory_RecordListDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	for i, score := range []float64{8, 12, 30} {
		if err := db.AIOpsRiskHistory.Record(ctx, "c1", base.Add(time.Duration(i)*time.Minute), score); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsRiskHistory.Record(ctx, "c1", base.Add(time.Minute), 15); err != nil {
		t.Fatal(err)
	}
	if err := db.AIOpsRiskHistory.Record(ctx, "c2", base, 99); err != nil {
		t.Fatal(err)
	}

	got, err := db.AIOpsRiskHistory.ListSince(ctx, "c1", base.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Score != 15 || got[1].Score != 30 || !got[0].At.Equal(base.Add(time.Minute)) {
		t.Fatalf("读回：%+v", got)
	}

	n, err := db.AIOpsRiskHistory.DeleteBefore(ctx, base.Add(time.Minute))
	if err != nil || n != 2 {
		t.Fatalf("清理：删了 %d 行，%v", n, err)
	}
	if all, _ := db.AIOpsRiskHistory.ListSince(ctx, "c1", time.Time{}); len(all) != 2 {
		t.Errorf("清理后剩下：%+v", all)
	}
}
