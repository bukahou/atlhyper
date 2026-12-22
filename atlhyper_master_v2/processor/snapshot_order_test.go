package processor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/model_v3/cluster"
)

var orderBase = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// orderSnap 一份快照：run 为空 = 旧版 Agent（不带进程与序号）；sec 为采集时刻（从 orderBase 算的秒）
func orderSnap(clusterID, run string, seq uint64, sec int) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		ClusterID:   clusterID,
		AgentRunID:  run,
		SnapshotSeq: seq,
		FetchedAt:   orderBase.Add(time.Duration(sec) * time.Second),
		OTel:        &cluster.OTelSnapshot{},
	}
}

// orderRig 真实的 Processor 与内存存储；记下补全与回调各看到了哪一份（集群:采集秒）
type orderRig struct {
	store    *memory.MemoryStore
	proc     Processor
	clock    time.Time
	mu       sync.Mutex
	enriched []string
	received []string
}

func (r *orderRig) EnrichSnapshot(clusterID string, s *cluster.ClusterSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enriched = append(r.enriched, fmt.Sprintf("%s:%d", clusterID, int(s.FetchedAt.Sub(orderBase)/time.Second)))
}

func newOrderRig() *orderRig {
	r := &orderRig{store: memory.NewMemoryStore(time.Hour, time.Minute, time.Hour), clock: orderBase}
	r.proc = NewProcessor(Config{Store: r.store, Enricher: r, Now: func() time.Time { return r.clock },
		OnSnapshotReceived: func(clusterID string) {
			s, _ := r.store.GetSnapshot(clusterID)
			r.mu.Lock()
			defer r.mu.Unlock()
			r.received = append(r.received, fmt.Sprintf("%s:%d", clusterID, int(s.FetchedAt.Sub(orderBase)/time.Second)))
		}})
	return r
}

func (r *orderRig) send(t *testing.T, s *cluster.ClusterSnapshot) {
	t.Helper()
	if err := r.proc.ProcessSnapshot(context.Background(), s.ClusterID, s); err != nil {
		t.Fatalf("ProcessSnapshot(%s %s#%d): %v", s.ClusterID, s.AgentRunID, s.SnapshotSeq, err)
	}
}

func (r *orderRig) latestSec(t *testing.T, clusterID string) int {
	t.Helper()
	s, _ := r.store.GetSnapshot(clusterID)
	if s == nil {
		t.Fatalf("%s 没有快照", clusterID)
	}
	return int(s.FetchedAt.Sub(orderBase) / time.Second)
}

func (r *orderRig) timelineSecs(clusterID string) []int {
	entries, _ := r.store.GetOTelTimeline(clusterID, time.Time{})
	out := make([]int, 0, len(entries))
	for _, e := range entries {
		out = append(out, int(e.Timestamp.Sub(orderBase)/time.Second))
	}
	return out
}

// 同一进程重复送到的、比已收下的更早采集的：不补全、不进时间线、不触发回调，存储里留着新的
func TestProcessSnapshot_SameRunRepeatAndLateIgnored(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "run-1", 1, 0))
	r.send(t, orderSnap("cluster-a", "run-1", 2, 10))
	r.send(t, orderSnap("cluster-a", "run-1", 2, 10)) // 同一份再到一次
	r.send(t, orderSnap("cluster-a", "run-1", 1, 0))  // 更早采集的那份后到
	r.send(t, orderSnap("cluster-a", "run-1", 4, 30)) // 中间丢了一份：照收
	r.send(t, orderSnap("cluster-a", "run-1", 3, 20)) // 丢的那份迟到：已有更新的，不收

	want := []string{"cluster-a:0", "cluster-a:10", "cluster-a:30"}
	if !slices.Equal(r.received, want) || !slices.Equal(r.enriched, want) {
		t.Errorf("回调 %v、补全 %v，应都为 %v", r.received, r.enriched, want)
	}
	if got := r.latestSec(t, "cluster-a"); got != 30 {
		t.Errorf("存储里留下的是 %d 秒那份，应为 30", got)
	}
	if got := r.timelineSecs("cluster-a"); !slices.Equal(got, []int{0, 10, 30}) {
		t.Errorf("时间线 %v，应为 [0 10 30]", got)
	}
}

// 较新的一份里有 HPA，较早采集的那份后到：存储里仍是带 HPA 的那份（处置读到的不会倒回去）
func TestProcessSnapshot_LateSnapshotDoesNotHideNewerObjects(t *testing.T) {
	r := newOrderRig()
	older := orderSnap("cluster-a", "run-1", 7, 0)
	newer := orderSnap("cluster-a", "run-1", 8, 16)
	newer.HPAs = []cluster.HorizontalPodAutoscaler{{}}
	r.send(t, newer)
	r.send(t, older)
	s, _ := r.store.GetSnapshot("cluster-a")
	if s == nil || len(s.HPAs) != 1 || s.SnapshotSeq != 8 {
		t.Fatalf("存储里应是较新、带 HPA 的那份：%+v", s)
	}
}

// 阳性对照：旧版 Agent（不带进程与序号）与现在一样处理 —— 来一份收一份，后到的覆盖先到的
func TestProcessSnapshot_LegacyAgentUnchanged(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "", 0, 10))
	r.send(t, orderSnap("cluster-a", "", 0, 10))
	r.send(t, orderSnap("cluster-a", "", 0, -20))
	want := []string{"cluster-a:10", "cluster-a:10", "cluster-a:-20"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
	if got := r.latestSec(t, "cluster-a"); got != -20 {
		t.Errorf("存储里留下 %d，旧版 Agent 应与现在一样是最后到的 -20", got)
	}
}

// 阳性对照：按顺序上报时每一份都收、都回调
func TestProcessSnapshot_InOrderAllAccepted(t *testing.T) {
	r := newOrderRig()
	for i := 1; i <= 5; i++ {
		r.send(t, orderSnap("cluster-a", "run-1", uint64(i), i*10))
	}
	if len(r.received) != 5 || len(r.enriched) != 5 || len(r.timelineSecs("cluster-a")) != 5 {
		t.Errorf("回调 %v、补全 %v，应各 5 次", r.received, r.enriched)
	}
}

// 别的集群不受影响：同样的进程名与序号在另一个集群照收
func TestProcessSnapshot_ClustersIndependent(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "run-1", 5, 50))
	r.send(t, orderSnap("cluster-b", "run-1", 1, 0))
	r.send(t, orderSnap("cluster-b", "run-1", 2, 10))
	r.send(t, orderSnap("cluster-a", "run-1", 5, 50))
	want := []string{"cluster-a:50", "cluster-b:0", "cluster-b:10"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
}

// Agent 换了进程（重启、滚动更新时新旧两个同时在报）：新进程的第一份收下，旧进程之后送到的不再收
func TestProcessSnapshot_NewRunTakesOver(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "run-old", 500, 0))
	r.send(t, orderSnap("cluster-a", "run-new", 1, 3))    // 新进程第一份：时钟比旧的早也收
	r.send(t, orderSnap("cluster-a", "run-old", 501, 10)) // 旧进程还在报：不收
	r.send(t, orderSnap("cluster-a", "run-new", 2, 13))
	r.send(t, orderSnap("cluster-a", "run-new", 1, 3)) // 新进程第一份重复到：不收
	want := []string{"cluster-a:0", "cluster-a:3", "cluster-a:13"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
}

// 新进程的第一份没收到（主控那时没在、或推送失败）：旧进程还在报时先不换；旧进程停报满 30 秒后改收新进程的
func TestProcessSnapshot_HandsOverAfterCurrentRunGoesQuiet(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "run-old", 500, 0))
	r.clock = orderBase.Add(10 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-new", 3, 10)) // 旧进程 10 秒前刚报过：不换
	r.clock = orderBase.Add(29 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-new", 5, 29)) // 停报 29 秒：仍不换
	r.clock = orderBase.Add(30 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-new", 6, 30)) // 满 30 秒：改收
	r.clock = orderBase.Add(31 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-old", 501, 31)) // 旧进程又报：已换走，不收
	want := []string{"cluster-a:0", "cluster-a:30"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
}

// 新进程起来又挂了（更新失败），旧进程一直在报：新进程停报满 30 秒后，旧进程的照收（不会一直收不到数据）
func TestProcessSnapshot_ReplacedRunComesBackWhenNewOneDies(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "run-old", 500, 0))
	r.send(t, orderSnap("cluster-a", "run-new", 1, 1))
	r.clock = orderBase.Add(10 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-old", 501, 10)) // 新进程 10 秒前刚报过：不收
	r.clock = orderBase.Add(31 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-old", 503, 31)) // 新进程停报满 30 秒：收旧进程的
	r.clock = orderBase.Add(41 * time.Second)
	r.send(t, orderSnap("cluster-a", "run-old", 504, 41))
	want := []string{"cluster-a:0", "cluster-a:1", "cluster-a:31", "cluster-a:41"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
}

// 升级与回退：旧版 Agent 之后来的新版照收；新版之后又来旧版（回退、或新旧同时在报）也照收（与现在一样）
func TestProcessSnapshot_LegacyAndVersionedInterleave(t *testing.T) {
	r := newOrderRig()
	r.send(t, orderSnap("cluster-a", "", 0, 0))
	r.send(t, orderSnap("cluster-a", "run-new", 4, 5))
	r.send(t, orderSnap("cluster-a", "", 0, 10))
	r.send(t, orderSnap("cluster-a", "run-new", 5, 15))
	want := []string{"cluster-a:0", "cluster-a:5", "cluster-a:10", "cluster-a:15"}
	if !slices.Equal(r.received, want) {
		t.Errorf("回调 %v，应为 %v", r.received, want)
	}
}

// 进程与序号要么都带、要么都不带；进程标识有长度上限
func TestProcessSnapshot_RejectsMalformedVersion(t *testing.T) {
	r := newOrderRig()
	for _, s := range []*cluster.ClusterSnapshot{
		orderSnap("cluster-a", "run-1", 0, 0),
		orderSnap("cluster-a", "", 3, 0),
		orderSnap("cluster-a", strings.Repeat("x", 65), 1, 0),
	} {
		if err := r.proc.ProcessSnapshot(context.Background(), "cluster-a", s); err == nil {
			t.Errorf("进程 %q 序号 %d 应拒收", s.AgentRunID, s.SnapshotSeq)
		}
	}
	if len(r.received) != 0 {
		t.Errorf("拒收的不应触发回调：%v", r.received)
	}
}

// 同一集群的补全、写入、回调一份一份来：回调还在跑时下一份等着，回调读到的是触发它的那一份；别的集群不等
func TestProcessSnapshot_SerializedPerCluster(t *testing.T) {
	store := memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var sawInFirst int
	proc := NewProcessor(Config{Store: store, OnSnapshotReceived: func(clusterID string) {
		if clusterID != "cluster-a" {
			return
		}
		once.Do(func() {
			close(entered)
			<-release
			s, _ := store.GetSnapshot(clusterID)
			sawInFirst = int(s.SnapshotSeq)
		})
	}})
	var wg sync.WaitGroup
	send := func(clusterID string, seq uint64) chan struct{} {
		done := make(chan struct{})
		s := orderSnap(clusterID, "run-1", seq, int(seq))
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(done)
			if err := proc.ProcessSnapshot(context.Background(), clusterID, s); err != nil {
				t.Error(err)
			}
		}()
		return done
	}
	send("cluster-a", 1)
	<-entered
	second := send("cluster-a", 2)
	select {
	case <-send("cluster-b", 1):
	case <-time.After(5 * time.Second):
		t.Fatal("另一个集群被同一集群的回调挡住了")
	}
	select {
	case <-second:
		t.Fatal("回调还没跑完，同一集群的下一份已经写进去了")
	default:
	}
	close(release)
	wg.Wait()
	if sawInFirst != 1 {
		t.Errorf("第一份的回调读到的是第 %d 份，应为 1", sawInFirst)
	}
	if s, _ := store.GetSnapshot("cluster-a"); s == nil || s.SnapshotSeq != 2 {
		t.Errorf("最后应留下第 2 份：%+v", s)
	}
}
