package atlhyper_master

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/record"
	aiopscore "AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/wiring"
	"AtlHyper/tools/bigcluster/agentside"
	"AtlHyper/tools/bigcluster/telemetry"
	"AtlHyper/tools/bigcluster/world"
)

// sizedCluster 100 个节点、3000 个 Pod、200 个服务在报链路的集群与处理它的主控（事件落库、检测、变更比对）；
// next 交一份新的快照并等它处理完，返回处理用了多久、分配了几次
func sizedCluster(t testing.TB) (next func() (time.Duration, uint64)) {
	t.Helper()
	db := sqlitetest.OpenAt(t, filepath.Join(t.TempDir(), "main.db"))
	repo.Init(db, sqlite.NewDialect())
	store := datahub.NewStore(datahub.Config{HeartbeatExpire: 45 * time.Second, SnapshotRetention: 15 * time.Minute})
	recorder := record.NewChangeRecorder(store, db.ChangeEvents)
	events := persist.NewEventPersistService(store, db.Event, persist.EventPersistConfig{RetentionDays: 30, MaxCount: 100000, CleanupInterval: time.Hour})
	engine := aiopscore.NewEngine(aiopscore.EngineConfig{Store: store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, IncidentRepo: db.AIOpsIncident,
		NodeReboots: recorder, Releases: recorder, Expected: wiring.InterruptionSources(db, store, recorder)})
	proc := processor.NewProcessor(processor.Config{Store: store, OnSnapshotReceived: func(clusterID string) {
		_ = events.Sync(clusterID)
		engine.OnSnapshot(clusterID)
		recorder.OnSnapshot(clusterID)
	}})
	if err := engine.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		proc.Stop()
		if err := engine.Stop(); err != nil {
			t.Errorf("停引擎：%v", err)
		}
	})
	now, seq := time.Now(), uint64(0)
	w := world.New(world.Size{Nodes: 100, PodsPerNode: 30}, now)
	return func() (time.Duration, uint64) {
		seq++
		now = now.Add(10 * time.Second)
		w.Step(now, 10*time.Second)
		snap := agentside.Snapshot(w, "c1", seq, now)
		snap.OTel = telemetry.Build(w, 200, now)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		if err := proc.ProcessSnapshot(context.Background(), "c1", snap); err != nil {
			t.Fatal(err)
		}
		proc.WaitIdle()
		took := time.Since(started)
		runtime.ReadMemStats(&after)
		return took, after.Mallocs - before.Mallocs
	}
}

// 100 个节点、3000 个 Pod 的一份快照，主控处理得完：上限放得很宽，只为拦住「多一个服务就把全部 Pod 再走一遍」这类写法
// （那样分配次数会翻几倍）。准确的数看 BenchmarkProcessSnapshot
func TestProcessSnapshot_StaysAffordable(t *testing.T) {
	if withoutRace.Rerun(t, "TestProcessSnapshot_StaysAffordable") {
		return
	}
	const maxTook, maxAllocs = 3 * time.Second, 700_000
	next := sizedCluster(t)
	next() // 第一份只当基线
	took, allocs := next()
	t.Logf("处理一份 %v，分配 %d 次", took, allocs)
	if took > maxTook || allocs > maxAllocs {
		t.Errorf("处理一份用了 %v、分配 %d 次，上限 %v、%d 次", took, allocs, maxTook, maxAllocs)
	}
}

func BenchmarkProcessSnapshot(b *testing.B) {
	next := sizedCluster(b)
	next()
	var took time.Duration
	var allocs uint64
	n := 0
	for b.Loop() {
		d, a := next()
		took, allocs, n = took+d, allocs+a, n+1
	}
	b.ReportMetric(float64(took.Milliseconds())/float64(n), "处理毫秒/份")
	b.ReportMetric(float64(allocs)/float64(n), "处理分配/份")
}
