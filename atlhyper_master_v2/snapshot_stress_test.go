package atlhyper_master_v2

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	aiopscore "AtlHyper/atlhyper_master_v2/aiops/core"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/processor"
	eventsync "AtlHyper/atlhyper_master_v2/service/sync"
)

// 四个集群同时各报 120 份快照（对象不断坏掉又恢复），同时几个协程翻事件列表与详情、另有一个不时关闭观察期满的，
// 写事件库时快时慢、快结束时写锁被占着一阵（之后的写入积压到停机前补上）：不锁死、不丢变化——每起事件的变化先后合理，最后库里的状态就是最后一次变化的
func TestSnapshotStress_ManyClustersWhilePagesRead(t *testing.T) {
	const clusters, rounds = 4, 120
	db := sqlitetest.OpenAt(t, filepath.Join(t.TempDir(), "main.db"))
	repo.Init(db, sqlite.NewDialect())
	busy := sqlitetest.BusyError(t)
	var writes atomic.Int64
	var locked atomic.Bool
	incidents := &gatedIncidentRepo{AIOpsIncidentRepository: db.AIOpsIncident, gate: func(context.Context, string, string) error {
		if locked.Load() {
			return busy
		}
		if writes.Add(1)%5 == 0 {
			time.Sleep(time.Duration(rand.IntN(3)) * time.Millisecond)
		}
		return nil
	}}
	// 时钟：每轮走 20 秒
	var ticks atomic.Int64
	start := time.Now().Add(-6 * time.Hour).Truncate(time.Second)
	now := func() time.Time { return start.Add(time.Duration(ticks.Load()) * 20 * time.Second) }

	store := datahub.NewStore(datahub.Config{EventRetention: 30 * time.Minute, HeartbeatExpire: 45 * time.Second, SnapshotRetention: 15 * time.Minute})
	recorder := changes.NewChangeRecorder(store, db.ChangeEvents)
	events := eventsync.NewEventPersistService(store, db.Event, eventsync.EventPersistConfig{RetentionDays: 30, MaxCount: 1000, CleanupInterval: time.Hour})
	engine := aiopscore.NewEngine(aiopscore.EngineConfig{Store: store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, IncidentRepo: incidents, SLORepo: db.SLO,
		RiskHistoryRepo: db.AIOpsRiskHistory, NodeReboots: recorder, Releases: recorder, Expected: interruptionSources(db, store, recorder), Now: now})
	var mu sync.Mutex
	published := map[string][]aiops.IncidentTransition{}
	engine.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		mu.Lock()
		defer mu.Unlock()
		published[tr.IncidentID] = append(published[tr.IncidentID], tr)
	})
	var inFlight [clusters]atomic.Int32
	index := func(id string) int { return int(id[len(id)-1] - '0') }
	proc := processor.NewProcessor(processor.Config{Store: store, OnSnapshotReceived: func(clusterID string) {
		at := &inFlight[index(clusterID)]
		if at.Add(1) != 1 {
			t.Errorf("%s 同时在处理两份", clusterID)
		}
		defer at.Add(-1)
		_ = events.Sync(clusterID)
		engine.OnSnapshot(clusterID)
		recorder.OnSnapshot(clusterID)
	}})
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	stop := make(chan struct{})
	var readers, agents sync.WaitGroup
	for range 3 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				list, _, err := engine.GetIncidents(ctx, aiops.IncidentQueryOpts{Limit: 20})
				if err != nil {
					t.Errorf("事件列表：%v", err)
					return
				}
				for _, inc := range list[:min(3, len(list))] {
					if _, err := engine.GetIncidentDetail(ctx, inc.ID); err != nil {
						t.Errorf("事件详情：%v", err)
						return
					}
					engine.CoGroupHold(inc.ID)
					engine.LinkedRoot(inc.ID)
					engine.GetEntityRisk(inc.ClusterID, inc.RootCause)
				}
			}
		})
	}
	var turn sync.WaitGroup
	next := make([]chan struct{}, clusters)
	for i := range clusters {
		next[i] = make(chan struct{})
		c := &flowCluster{id: fmt.Sprintf("cluster-%d", i), run: "run", born: start.Add(-24 * time.Hour), nodes: []string{"node-1"}, downNodes: map[string]time.Time{}, apps: []*flowApp{
			{ns: "shop", name: "checkout", node: "node-1", replicas: 1}, {ns: "shop", name: "cart", node: "node-1", replicas: 1, calls: []string{"checkout"}}, {ns: "data", name: "db", node: "node-1", replicas: 2}}}
		agents.Go(func() {
			dice := rand.New(rand.NewPCG(uint64(i), 7))
			for range next[i] {
				for _, a := range c.apps {
					switch {
					case !a.crashing && dice.IntN(12) == 0:
						a.crash(now())
					case a.crashing && now().Sub(a.since) > 8*time.Minute:
						a.heal(now())
					}
				}
				c.seq++
				if err := proc.ProcessSnapshot(ctx, c.id, c.snapshot(now())); err != nil {
					t.Errorf("收快照：%v", err)
				}
				turn.Done()
			}
		})
	}
	for n := range rounds {
		locked.Store(n >= rounds-15 && n < rounds-10)
		turn.Add(clusters)
		for i := range clusters {
			next[i] <- struct{}{}
		}
		turn.Wait()
		if n%8 != 0 { // 多数时候等处理完再走下一轮，每 8 轮有一轮不等（来不及处理的那种）
			proc.WaitIdle()
		}
		ticks.Add(1)
	}
	for i := range clusters {
		close(next[i])
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		agents.Wait()
		proc.Stop()
		close(stop)
		readers.Wait()
		if err := engine.Stop(); err != nil {
			t.Errorf("停引擎：%v", err)
		}
	}()
	select {
	case <-finished:
	case <-time.After(time.Minute):
		t.Fatal("停不下来：有人拿着锁不放，或在等一把等不到的锁")
	}

	if len(published) < 2*clusters {
		t.Fatalf("只开了 %d 起，压不出什么", len(published))
	}
	for id, list := range published {
		if list[0].Kind != aiops.TransitionCreated || slices.ContainsFunc(list[1:], func(tr aiops.IncidentTransition) bool { return tr.Kind == aiops.TransitionCreated }) {
			t.Errorf("%s 的变化先后不对：%v", id, kindsOf(list))
		}
		for i := 1; i < len(list); i++ {
			if list[i].At.Before(list[i-1].At) || list[i].FromState != list[i-1].ToState {
				t.Errorf("%s 第 %d 条接不上：%v", id, i, kindsOf(list))
			}
		}
		row, err := db.AIOpsIncident.GetByID(ctx, id)
		if last := list[len(list)-1]; err != nil || row == nil || row.State != string(last.ToState) || row.Recurrence != last.Recurrence {
			t.Errorf("%s 库里 %+v，最后一次变化 %s → %s（%v）", id, row, last.FromState, last.ToState, err)
		}
	}
	t.Logf("开了 %d 起，写事件库 %d 次", len(published), writes.Load())
}

func kindsOf(list []aiops.IncidentTransition) []aiops.TransitionKind {
	out := make([]aiops.TransitionKind, len(list))
	for i, tr := range list {
		out[i] = tr.Kind
	}
	return out
}
