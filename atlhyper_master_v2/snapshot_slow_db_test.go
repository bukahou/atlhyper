package atlhyper_master_v2

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	aiopscore "AtlHyper/atlhyper_master_v2/aiops/core"
	"AtlHyper/atlhyper_master_v2/aiops/expected"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/processor"
)

// slowWindows 读维护时段每次多等一会儿
type slowWindows struct {
	expected.Windows
	delay time.Duration
}

func (w slowWindows) List(ctx context.Context) ([]*database.MaintenanceWindow, error) {
	time.Sleep(w.delay)
	return w.Windows.List(ctx)
}

// 库慢的时候（写一步 20 毫秒、读一次维护时段 150 毫秒）east 一轮开三起：两个集群的 Agent 报快照都马上有回应，
// 这期间翻事件列表、west 的检测都不跟着慢。各段用时记在日志里
func TestSnapshotSlowDB_ResponsesAndPagesStayFast(t *testing.T) {
	db := sqlitetest.OpenAt(t, filepath.Join(t.TempDir(), "main.db"))
	repo.Init(db, sqlite.NewDialect())
	slow := false
	incidents := &gatedIncidentRepo{AIOpsIncidentRepository: db.AIOpsIncident, gate: func(context.Context, string, string) error {
		if slow {
			time.Sleep(20 * time.Millisecond)
		}
		return nil
	}}
	start := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	clock := start
	store := datahub.NewStore(datahub.Config{EventRetention: 30 * time.Minute, HeartbeatExpire: 45 * time.Second, SnapshotRetention: 15 * time.Minute})
	engine := aiopscore.NewEngine(aiopscore.EngineConfig{Store: store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, IncidentRepo: incidents, SLORepo: db.SLO,
		Expected: expected.Judges{expected.NewWindowJudge(slowWindows{db.MaintenanceWindows, 150 * time.Millisecond})}, Now: func() time.Time { return clock }})
	var mu sync.Mutex
	handled := map[string]time.Time{} // 集群 → 最近一份处理完的时刻
	proc := processor.NewProcessor(processor.Config{Store: store, OnSnapshotReceived: func(clusterID string) {
		engine.OnSnapshot(clusterID)
		mu.Lock()
		handled[clusterID] = time.Now()
		mu.Unlock()
	}})
	idle := func() {
		if p, ok := any(proc).(interface{ WaitIdle() }); ok {
			p.WaitIdle()
		}
	}
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Stop() })
	apps := func(ns string) []*flowApp {
		return []*flowApp{{ns: ns, name: "checkout", node: "node-1", replicas: 1}, {ns: ns, name: "cart", node: "node-1", replicas: 1}, {ns: ns, name: "db", node: "node-1", replicas: 1}}
	}
	east := &flowCluster{id: "east", run: "run", born: start.Add(-24 * time.Hour), nodes: []string{"node-1"}, apps: apps("shop")}
	west := &flowCluster{id: "west", run: "run", born: start.Add(-24 * time.Hour), nodes: []string{"node-1"}, apps: apps("shop")}
	report := func(c *flowCluster) time.Duration {
		c.seq++
		snap := c.snapshot(clock)
		from := time.Now()
		if err := proc.ProcessSnapshot(context.Background(), c.id, snap); err != nil {
			t.Error(err)
		}
		return time.Since(from)
	}
	for _, a := range east.apps {
		a.crash(clock)
	}
	for range 12 { // 开始计时，差一轮满 2 分钟
		report(east)
		report(west)
		idle()
		clock = clock.Add(10 * time.Second)
	}

	slow = true
	var wg sync.WaitGroup
	var eastTook, westTook time.Duration
	var pages []time.Duration
	from := time.Now()
	wg.Go(func() { eastTook = report(east) }) // 这一轮开三起
	time.Sleep(20 * time.Millisecond)
	wg.Go(func() { westTook = report(west) })
	stop := make(chan struct{})
	var reading sync.WaitGroup
	reading.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			at := time.Now()
			if _, _, err := engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{Limit: 20}); err != nil {
				t.Error(err)
			}
			pages = append(pages, time.Since(at))
			time.Sleep(5 * time.Millisecond)
		}
	})
	wg.Wait()
	idle()
	close(stop)
	reading.Wait()
	slow = false

	mu.Lock()
	eastDone, westDone := handled["east"].Sub(from), handled["west"].Sub(from)
	mu.Unlock()
	slices.Sort(pages)
	list, _, err := engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 20})
	if err != nil || len(slices.DeleteFunc(list, func(inc *aiops.Incident) bool { return !strings.Contains(inc.Subject, "/deployment/") })) != 3 {
		t.Fatalf("前提：这一轮开了三起工作负载的：%d %v", len(list), err)
	}
	ms := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	t.Logf("回应：east %s、west %s；处理完：east %s、west %s；事件列表 %d 次：中位 %s、最慢 %s",
		ms(eastTook), ms(westTook), ms(eastDone), ms(westDone), len(pages), ms(pages[len(pages)/2]), ms(pages[len(pages)-1]))
	if eastTook > 200*time.Millisecond || westTook > 200*time.Millisecond {
		t.Errorf("回应等了处理：east %s、west %s", eastTook, westTook)
	}
	if westDone > eastDone/2 {
		t.Errorf("west 的检测跟着 east 慢：%s（east %s）", westDone, eastDone)
	}
	// 几百次里偶尔一次是这台机器自己顿了一下；等着处理的话，一轮要好几秒，不会只慢一次
	if most, slowest := pages[len(pages)*98/100], pages[len(pages)-1]; most > 300*time.Millisecond || slowest > time.Second {
		t.Errorf("事件列表 98%% 在 %s 以内、最慢 %s", most, slowest)
	}
}
