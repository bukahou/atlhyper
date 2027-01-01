package atlhyper_master_v2

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

var updateFlow = flag.Bool("update-flow", false, "按现在的代码重写 testdata/snapshot_flow.golden")

// writeFlow 这一次的结果另写一份（与基准对着看用）
var writeFlow = flag.String("write-flow", "", "这一次的结果写到这个文件")

const flowGolden = "testdata/snapshot_flow.golden"

// 一串录好的快照（三个集群，几天的假时间）走完收快照 → 检测 → 开事件 → 归组 → 通知 → 调查 → 方案的整条路，
// 引擎发出的每一条变化、发出去的每一条通知、各表的内容、每起事件的详情页都与基准逐条相同
func TestSnapshotFlow_SameAsRecorded(t *testing.T) {
	if withoutRace.Rerun(t, "TestSnapshotFlow_SameAsRecorded") {
		return
	}
	local := time.Local
	time.Local = time.UTC // 结果里的时刻不随机器的时区变
	defer func() { time.Local = local }()
	got := ""
	synctest.Test(t, func(t *testing.T) { got = playSnapshotFlow(t) })
	if *updateFlow {
		if err := os.WriteFile(flowGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if *writeFlow != "" {
		if err := os.WriteFile(*writeFlow, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(flowGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got == string(raw) {
		return
	}
	want, have := strings.Split(string(raw), "\n"), strings.Split(got, "\n")
	shown := 0
	for i := 0; i < max(len(want), len(have)) && shown < 5; i++ {
		var w, h string
		if i < len(want) {
			w = want[i]
		}
		if i < len(have) {
			h = have[i]
		}
		if w != h {
			shown++
			from := differsAt(w, h)
			t.Errorf("第 %d 行与基准不同\n这一行：%.200s\n基准：…%.400s\n现在：…%.400s", i+1, w, w[from:], h[from:])
		}
	}
}

// differsAt 两行从哪里开始不同，往前留一小段看得出是哪一项（不切在一个字中间）
func differsAt(a, b string) int {
	at := 0
	for at < min(len(a), len(b)) && a[at] == b[at] {
		at++
	}
	for at = max(at-80, 0); at > 0 && !utf8.RuneStart(a[at]); at-- {
	}
	return at
}

// playSnapshotFlow 剧本：每一段写明要走到的情形
func playSnapshotFlow(t *testing.T) string {
	r := newFlowRig(t)
	born := time.Now().Add(-24 * time.Hour)
	restart := func(ns, name string) string {
		return fmt.Sprintf(`{"kind":"restart","target":{"kind":"Deployment","namespace":%q,"name":%q}}`, ns, name)
	}
	east := &flowCluster{id: "east", run: "run-east", born: born, nodes: []string{"node-1", "node-2", "node-3"}, downNodes: map[string]time.Time{}, apps: []*flowApp{
		{ns: "shop", name: "checkout", node: "node-1", replicas: 1, healsOnRestart: true},
		{ns: "store", name: "front", node: "node-1", replicas: 1, calls: []string{"gateway"}},
		{ns: "store", name: "gateway", node: "node-1", replicas: 2, calls: []string{"orders"}},
		{ns: "store", name: "orders", node: "node-2", replicas: 2, calls: []string{"orders-db"}},
		{ns: "store", name: "orders-db", node: "node-2", replicas: 1},
		{ns: "web", name: "page-a", node: "node-1", replicas: 1},
		{ns: "web", name: "page-b", node: "node-2", replicas: 1},
		{ns: "web", name: "page-c", node: "node-2", replicas: 1},
		{ns: "edge", name: "proxy", node: "node-3", replicas: 1},
		{ns: "edge", name: "cache", node: "node-3", replicas: 1},
		{ns: "ops", name: "batch", node: "node-1", replicas: 1},
		{ns: "ops", name: "report", node: "node-1", replicas: 1},
		{ns: "find", name: "search", node: "node-2", replicas: 1},
		{ns: "find", name: "indexer", node: "node-2", replicas: 1},
	}}
	west := &flowCluster{id: "west", run: "run-west", born: born, nodes: []string{"node-1"}, downNodes: map[string]time.Time{}, apps: []*flowApp{
		{ns: "pay", name: "ledger", node: "node-1", replicas: 1},
		{ns: "pay", name: "invoice", node: "node-1", replicas: 1},
	}}
	north := &flowCluster{id: "north", run: "run-north", born: born, nodes: []string{"node-1"}, downNodes: map[string]time.Time{}, apps: []*flowApp{
		{ns: "data", name: "sync", node: "node-1", replicas: 1},
		{ns: "data", name: "loader", node: "node-1", replicas: 1},
	}}
	r.clusters = []*flowCluster{east, west, north}
	r.script["shop/deployment/checkout"] = flowInvestigation{takes: 63 * time.Second, changes: []string{restart("shop", "checkout"),
		`{"kind":"set_resources","target":{"kind":"Deployment","namespace":"shop","name":"checkout"},"container":"app","limits":{"memory":"1Gi"}}`}}
	r.script["data/deployment/sync"] = flowInvestigation{takes: 63 * time.Second, changes: []string{restart("data", "sync")}}
	r.script["find/deployment/search"] = flowInvestigation{takes: 243 * time.Second, changes: []string{restart("find", "indexer")}}
	r.script["web/deployment/page-a"] = flowInvestigation{takes: 283 * time.Second}
	const step = 20 * time.Second

	r.run(18*time.Minute, step)

	// 开立 → 升级 → 自动调查 → 自己重启 → 恢复 → 一小时内又出问题（复发）→ 再恢复
	east.app("checkout").crash(time.Now())
	r.run(9*time.Minute, step)
	r.page("checkout 重启之后")
	r.run(25*time.Minute, step)
	east.app("checkout").crash(time.Now())
	r.run(3*time.Minute, step)
	east.app("checkout").heal(time.Now())
	r.run(18*time.Minute, step)

	// 因果归并：库先坏，上游的错误跟着上来；被连带的对象
	east.app("orders-db").crash(time.Now())
	r.run(30*time.Second, step)
	east.app("orders").failing = 400
	r.run(20*time.Second, step)
	east.app("gateway").failing, east.app("front").failing = 80, 30 // front 自己够不上开事件，只算被连带
	r.run(7*time.Minute, step)
	r.page("因果归并")
	for _, name := range []string{"orders-db", "orders", "gateway", "front"} {
		east.app(name).heal(time.Now())
	}
	r.run(20*time.Minute, step)

	// 同一次发布带出三起，几起同时开立：归成一组，自动调查只有一个名额，别的一起在排队；同时主控的库被占住写锁 40 秒
	for _, name := range []string{"page-a", "page-b", "page-c"} {
		east.app(name).release("web", "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", time.Now())
	}
	r.run(40*time.Second, step)
	// 错开一轮：同一轮里几个主体先评估哪个不定，会定不下哪一起先开立、当代表
	for _, name := range []string{"page-a", "page-b", "page-c"} {
		east.app(name).crash(time.Now())
		r.run(step, step)
	}
	west.app("ledger").crash(time.Now())
	r.run(4*time.Minute, step)
	west.app("invoice").crash(time.Now())
	r.run(3*time.Minute, step)
	r.page("调查排队")
	r.run(110*time.Second, step)
	for _, name := range []string{"page-a", "page-b", "page-c"} {
		east.app(name).heal(time.Now())
	}
	west.app("invoice").heal(time.Now())
	r.run(4*time.Minute+40*time.Second, step)
	busy := sqlitetest.BusyError(t)
	r.incidents.gate = func(context.Context, string, string) error { return busy }
	r.run(40*time.Second, step)
	r.page("写锁被占着")
	r.incidents.gate = nil
	r.run(8*time.Minute, step)

	// 失联：west 停报，进行中的事件按失联关闭；回来后还在坏，另开一起
	west.silent = true
	// 节点不就绪：节点与它上面的几起归成一组
	east.downNodes["node-3"] = time.Now()
	r.run(12*time.Minute, step)
	delete(east.downNodes, "node-3")
	r.run(35*time.Minute, step)
	west.silent, west.run, west.seq = false, "run-west-2", 0
	r.run(6*time.Minute, step)
	west.app("ledger").heal(time.Now())

	// 计划内：维护时段里断的两起，一起在时段里恢复（到点关），一起到点还没好（转成正常故障）
	begins, ends := time.Now().UTC().Truncate(time.Second), time.Now().UTC().Truncate(time.Second).Add(25*time.Minute)
	r.must(r.db.MaintenanceWindows.Create(t.Context(), &database.MaintenanceWindow{Name: "换机柜", ClusterID: "east", Namespace: "ops", Kind: database.MaintenanceOnce,
		StartsAt: &begins, EndsAt: &ends, TimeZone: "UTC", Enabled: true, CreatedBy: "alice"}, 100))
	east.app("batch").crash(time.Now())
	r.run(step, step)
	east.app("report").crash(time.Now())
	r.run(10*time.Minute, step)
	east.app("batch").heal(time.Now())
	r.page("维护时段里")
	r.run(25*time.Minute, step)
	east.app("report").heal(time.Now())
	r.run(15*time.Minute, step)

	// 查的时候恢复了（不给方案），同一轮里又出问题：按那份结论补建方案；期间重启一次主控
	east.app("search").crash(time.Now())
	r.run(4*time.Minute+30*time.Second, step)
	east.app("search").gone = true // 查到一半对象被删：2 分钟后进恢复观察，报告在那之后才交
	r.run(7*time.Minute, step)
	r.page("查的时候恢复了")
	east.app("search").gone = false
	east.app("search").crash(time.Now())
	r.run(4*time.Minute, step)
	r.page("又出问题")
	r.restart(20 * time.Second)
	r.run(4*time.Minute, step)
	east.app("search").heal(time.Now())
	r.run(12*time.Minute, step)

	// 待核实：重启下发了、结果没回来，也没好；没核实之前同一对象不再自己动手
	north.mute = true
	north.app("sync").crash(time.Now())
	r.run(25*time.Minute, step)
	r.page("结果没回来")
	north.app("sync").heal(time.Now())
	north.mute = false
	r.run(85*time.Minute, time.Minute)
	north.app("sync").crash(time.Now())
	r.run(12*time.Minute, step)
	north.app("sync").heal(time.Now())
	r.run(15*time.Minute, step)

	// 引擎外（自带检测）开的三起，几十秒内先后开立：归成一组；其中一起挂在集群里的服务上，随它的源头归并
	r.external("store/service/orders", "orders.example.com")
	east.app("orders-db").crash(time.Now())
	r.run(30*time.Second, step)
	r.external("web/service/page-a", "a.example.com")
	r.external("web/service/page-b", "b.example.com")
	r.run(6*time.Minute, step)
	r.page("自带检测开的")
	r.externalRecover()
	east.app("orders-db").heal(time.Now())
	r.run(20*time.Minute, step)

	// 同一份快照重复送到、别的进程的快照插进来：不再处理
	east.app("proxy").crash(time.Now())
	for range 18 {
		r.round()
		east.seq--
		r.round()
		stray := *east
		stray.run, stray.seq = "run-stray", 7
		r.clusters = append(r.clusters, &stray)
		r.round()
		r.clusters = r.clusters[:3]
		time.Sleep(step)
	}
	east.app("proxy").heal(time.Now())

	// 观察期满：没升级过的 6 小时、升级过的 48 小时
	r.idle(3*time.Hour, 10*time.Minute)
	r.planner.Stop() // 剩下的两天只等观察期满：方案与通知的定时任务停掉，省得空转
	r.notify.Stop()
	r.idle(47*time.Hour, 10*time.Minute)
	r.page("都关了")
	return r.dump()
}

// external 自带检测开一起事件（与告警条件模块交给引擎的一样）
func (r *flowRig) external(subject, host string) {
	now := time.Now()
	id := incident.NewIncidentID(now)
	member := &aiops.EntityRisk{EntityKey: subject, EntityType: aiops.ExtractEntityType(subject), RLocal: 0.6, RFinal: 0.6, FirstAnomaly: now.Unix()}
	risk := &aiops.SubjectRisk{SubjectKey: subject, RFinal: 0.6, Lead: member, Members: []*aiops.EntityRisk{member}}
	tr := aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: id, ClusterID: "east", SubjectKey: subject, RootCause: subject, FromState: aiops.StateHealthy, ToState: aiops.StateWarning,
		Severity: "high", RFinal: 0.6, PeakRisk: 0.6, Occurrences24h: 1, At: now, EpisodeStartedAt: now.Add(-time.Minute), Members: []string{subject},
		Detector: &aiops.DetectorTrigger{Key: string(model.DetectorProbeUnreachable), Target: host}}
	r.opened = append(r.opened, tr)
	r.engine.RecordExternalTransition(context.Background(), tr, risk)
	r.settle()
}

// externalRecover 自带检测开的几起都恢复、关闭
func (r *flowRig) externalRecover() {
	for _, tr := range r.opened {
		tr.At, tr.EpisodeStartedAt = time.Now(), time.Time{}
		tr.Kind, tr.FromState, tr.ToState, tr.ClearedAt, tr.ProbeOKAt = aiops.TransitionRecoveryStarted, aiops.StateWarning, aiops.StateRecovery, tr.At.Add(-time.Minute), tr.At.Add(-time.Minute)
		r.engine.RecordExternalTransition(context.Background(), tr, nil)
		tr.Kind, tr.FromState, tr.ToState = aiops.TransitionClosed, aiops.StateRecovery, aiops.StateStable
		tr.At = tr.At.Add(time.Second)
		r.engine.RecordExternalTransition(context.Background(), tr, nil)
		r.settle()
	}
	r.opened = nil
}
