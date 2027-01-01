package live

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type memHistory struct {
	mu     sync.Mutex
	writes [][]database.WorkloadRevision
}

func (m *memHistory) UpsertWorkloadRevisions(_ context.Context, rows []database.WorkloadRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, rows)
	return nil
}

// 同一个摘要只记一行，之后只把最后看到的时刻往后推；不到写库间隔的不重写；换了镜像新起一行；工作负载按落点的 K8s 命名空间记
func TestHistory_OneRowPerDigest(t *testing.T) {
	store := &memHistory{}
	h := NewWorkloadHistory(store)
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	v1 := snapAt("shop-run", pod("shop-run", "checkout-1-a", "checkout-1", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA)))
	h.Observe("cluster-a", v1, t0)
	if err := h.Flush(context.Background(), t0); err != nil {
		t.Fatal(err)
	}
	if len(store.writes) != 1 || len(store.writes[0]) != 1 {
		t.Fatalf("第一次看到写一行：%+v", store.writes)
	}
	w := store.writes[0][0]
	if w.ClusterID != "cluster-a" || w.K8sNamespace != "shop-run" || w.Kind != "Deployment" || w.Workload != "checkout" || w.Container != "app" ||
		w.Digest != digA || w.ImageRef != "ghcr.io/example-org/checkout:dev-1111111" || !w.FirstSeen.Equal(t0) || !w.LastSeen.Equal(t0) {
		t.Errorf("一行的内容：%+v", w)
	}
	h.Observe("cluster-a", v1, t0.Add(time.Minute))
	_ = h.Flush(context.Background(), t0.Add(time.Minute))
	if len(store.writes) != 1 {
		t.Errorf("不到写库间隔的不重写：%d 次", len(store.writes))
	}
	h.Observe("cluster-a", v1, t0.Add(HistoryFlushEvery+time.Minute))
	_ = h.Flush(context.Background(), t0.Add(HistoryFlushEvery+time.Minute))
	if len(store.writes) != 2 || !store.writes[1][0].FirstSeen.Equal(t0) || !store.writes[1][0].LastSeen.Equal(t0.Add(HistoryFlushEvery+time.Minute)) {
		t.Errorf("只推后最后看到的时刻：%+v", store.writes)
	}
	v2 := snapAt("shop-run", pod("shop-run", "checkout-2-a", "checkout-2", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-2222222", digB)))
	h.Observe("cluster-a", v2, t0.Add(time.Hour))
	_ = h.Flush(context.Background(), t0.Add(time.Hour))
	last := store.writes[len(store.writes)-1]
	if len(last) != 1 || last[0].Digest != digB || !last[0].FirstSeen.Equal(t0.Add(time.Hour)) {
		t.Errorf("换了镜像新起一行：%+v", last)
	}
}

// 不属于工作负载的 Pod（裸 Pod、Job）与没有摘要的容器不记；多容器的各记各的；很久没看到的从内存里放掉
func TestHistory_SkipsAndForgets(t *testing.T) {
	store := &memHistory{}
	h := NewWorkloadHistory(store)
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	bare := pod("shop", "debug", "", "node-a", ctr("app", "example/debug:1", digA))
	bare.Summary.OwnerKind = ""
	noDigest := ctr("app", "ghcr.io/example-org/checkout:dev-1111111", "")
	noDigest.ImageID = ""
	snap := snapAt("shop", bare,
		pod("shop", "checkout-1-a", "checkout-1", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA), ctr("proxy", "example/proxy:1", digB)),
		pod("shop", "checkout-1-b", "checkout-1", "node-a", noDigest))
	h.Observe("cluster-a", snap, t0)
	_ = h.Flush(context.Background(), t0)
	if len(store.writes) != 1 || len(store.writes[0]) != 2 {
		t.Fatalf("工作负载的两个容器各一行（同一摘要的几个 Pod 一行）：%+v", store.writes)
	}
	_ = h.Flush(context.Background(), t0.Add(historyForget+time.Hour))
	if n := h.size(); n != 0 {
		t.Errorf("很久没看到的从内存里放掉：还剩 %d", n)
	}
}
