package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestTracedServiceWorkloadRepo(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	r := db.TracedServiceWorkloads
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

	rows := []database.TracedServiceWorkload{
		{ClusterID: "c1", Namespace: "shop", Service: "gateway-dev", Deployment: "gateway", LastSeen: t0, ConfirmedAt: t0.Add(time.Hour)},
		{ClusterID: "c2", Namespace: "shop", Service: "gateway-dev", Deployment: "gw", LastSeen: t0.Add(-48 * time.Hour), ConfirmedAt: t0.Add(-40 * 24 * time.Hour)},
	}
	if err := r.Upsert(ctx, rows); err != nil {
		t.Fatal(err)
	}
	got := listByCluster(t, r)
	if len(got) != 2 || got["c1"].Deployment != "gateway" || !got["c1"].LastSeen.Equal(t0) || !got["c1"].ConfirmedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("读回：%+v", got)
	}

	// 同一个键再写：整行替换（Deployment 改了、时刻往后）
	moved := rows[0]
	moved.Deployment, moved.LastSeen, moved.ConfirmedAt = "gateway-v2", t0.Add(2*time.Hour), t0.Add(2*time.Hour)
	if err := r.Upsert(ctx, []database.TracedServiceWorkload{moved}); err != nil {
		t.Fatal(err)
	}
	if got := listByCluster(t, r)["c1"]; got.Deployment != "gateway-v2" || !got.LastSeen.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("替换后：%+v", got)
	}

	// 很久没确认过的（集群不再上报）清掉
	n, err := r.DeleteConfirmedBefore(ctx, t0.Add(-30*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("清掉 30 天没确认的：%d %v", n, err)
	}
	if _, ok := listByCluster(t, r)["c2"]; ok {
		t.Error("c2 那行应已清掉")
	}

	if err := r.Delete(ctx, []database.TracedServiceWorkloadKey{{ClusterID: "c1", Namespace: "shop", Service: "gateway-dev"}}); err != nil {
		t.Fatal(err)
	}
	if all, err := r.ListAll(ctx); err != nil || len(all) != 0 {
		t.Errorf("删后：%+v %v", all, err)
	}
	if err := r.Upsert(ctx, nil); err != nil {
		t.Errorf("空的一批不算错：%v", err)
	}
	if err := r.Delete(ctx, nil); err != nil {
		t.Errorf("空的一批不算错：%v", err)
	}
}

func listByCluster(t *testing.T, r database.TracedServiceWorkloadRepository) map[string]database.TracedServiceWorkload {
	t.Helper()
	all, err := r.ListAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]database.TracedServiceWorkload{}
	for _, row := range all {
		out[row.ClusterID] = row
	}
	return out
}
