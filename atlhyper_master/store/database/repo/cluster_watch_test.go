package repo_test

import (
	"context"
	"testing"
	"time"
)

// 开始看的时刻：没记过是零值；记过就不动，按集群分开
func TestClusterWatch_KeepsFirst(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if got, err := db.ClusterWatch.StartedAt(ctx, "c1"); err != nil || !got.IsZero() {
		t.Fatalf("没记过：%v %v", got, err)
	}
	for _, when := range []time.Time{at, at.Add(time.Hour), at.Add(-time.Hour)} {
		if err := db.ClusterWatch.Start(ctx, "c1", when); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := db.ClusterWatch.StartedAt(ctx, "c1"); err != nil || !got.Equal(at) {
		t.Errorf("记过就不动：%v %v", got, err)
	}
	if got, _ := db.ClusterWatch.StartedAt(ctx, "c2"); !got.IsZero() {
		t.Errorf("别的集群：%v", got)
	}
}
