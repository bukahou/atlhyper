package atlhyper_master_v2

import (
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/probe"
)

// nodeGrace 节点失联后多久被标成不就绪；nodeEvict 再过多久上面的 Pod 被赶走、在别处重建
const (
	nodeGrace = 40 * time.Second
	nodeEvict = 5 * time.Minute
)

type sceneNode struct {
	name     string
	cordoned bool
	// fullDisk 磁盘快满：K8s 标出磁盘压力、赶走上面的 Pod、不再往上排
	fullDisk bool
	// blind 这台的 Agent 没了：节点读数、容器日志都没有；skew 这台的时钟快多少（负 = 慢）
	blind bool
	skew  time.Duration
	// beat kubelet 最近一次用这台自己的钟写的「我还在」，beatAt 真的什么时候写的
	beat, beatAt time.Time
	// disk 磁盘用了几成（百分数；0 = 照平时）：只有这台的 Agent 看得到
	disk float64
	// data 另外插着的数据盘
	data []*sceneDisk
	// lostAt 从什么时候起连不上；零 = 好着
	lostAt, readySince time.Time
	// load CPU 比平时多用几个百分点
	load     change
	wander   drift
	cpu, mem float64
}

// markedLost 已被标成不就绪
func (n *sceneNode) markedLost(now time.Time) bool {
	return !n.lostAt.IsZero() && now.Sub(n.lostAt) >= nodeGrace
}

// sceneCron 一个定时任务与它最近跑过的几次
type sceneCron struct {
	ns, name, schedule string
	runs               []sceneRun
}

type sceneRun struct {
	start, finish time.Time // finish 零 = 还在跑
	failed        bool
}

// sceneWorld 一个小集群：三台节点、几个互相调用的服务、对外的入口、定时任务，与它们的请求、日志、探测。
// 检测情形改它的样子，快照按它现拼（挂在 flowCluster.extra 上，送快照与心跳照旧由重放工具做）
type sceneWorld struct {
	rng   *rand.Rand
	born  time.Time
	nodes []*sceneNode
	apps  []*sceneApp
	crons []*sceneCron

	// evicted 因节点压力被赶走的 Pod：对象留着，状态是 Failed
	evicted []evictedPod
	// conditions 工作负载带上 Available、Progressing 两个条件；syncs Argo CD 的应用与最近几次同步
	conditions bool
	syncs      map[string][]cluster.ArgoSync
	// cutOff 从外面进不来（1 = 断着）；集群里照常
	cutOff change
	// redis 集群里认得出的 Redis
	redis []*sceneRedis
	// sampled 链路只采了几成（nil = 全采）：服务的统计只看得到这么多，入口与错误日志照全部算
	sampled change
	// road 快照送到主控的路（nil = 当场送到、时钟一致）；twin 同时还有的另一个集群
	road *sceneRoad
	twin *sceneWorld

	// opened 从什么时候开始放；hours 放过的各小时的合计（主控存着的按小时的统计从这里来）；seed 开场之前那几天用
	opened time.Time
	hours  sceneHours
	seed   uint64

	filled time.Time               // 请求生成到哪一格了
	newest cluster.SignalFreshness // 库里各信号最新一条的时刻：指标一直在来，链路有请求才有
	otel   *cluster.OTelSnapshot   // Agent 手里最近一次查到的（30 秒刷新一次）
	otelAt time.Time
	// awayFrom / awayTo 上一次 Agent 不在的那一段：外部探测是 Agent 自己打的，这一段没有；justStarted 刚起来，第一份快照还没带遥测
	awayFrom, awayTo time.Time
	justStarted      bool

	mu sync.Mutex
	// attempts 各域名最近几次探测，新的在前（自带检测在自己的定时循环里读）
	attempts map[string][]probe.Attempt
	// queriesFail 遥测的存储查不了；collectorStopped 采集器停了：查得了，只是没有新数据；offline Agent 联系不上
	queriesFail, collectorStopped, offline bool
	// storeDown Station 刚起来、存储还没就绪过：各路都标没查到，也没有上一份（与 queriesFail 一起设）
	storeDown bool
	// oldAgent 旧版 Agent：服务统计不带每一分钟自己的数
	oldAgent bool
	claimWorld
}

// otelSignals Station 标得出查没查到的几路
var otelSignals = []string{cluster.OTelSignalAPMServices, cluster.OTelSignalLogs, cluster.OTelSignalRuntime, cluster.OTelSignalNodeMetrics, cluster.OTelSignalIngressSLO, cluster.OTelSignalTopology}

func newSceneWorld(seed uint64) *sceneWorld {
	now := time.Now()
	w := &sceneWorld{rng: rand.New(rand.NewPCG(seed, 7)), born: now.Add(-30 * 24 * time.Hour), attempts: map[string][]probe.Attempt{},
		opened: now, hours: sceneHours{}, seed: seed, oldAgent: *oldAgents}
	for _, name := range []string{"node-1", "node-2", "node-3"} {
		w.nodes = append(w.nodes, &sceneNode{name: name, readySince: w.born})
	}
	w.add(&sceneApp{ns: "web", name: "front", want: 2, rps: 9, swing: 0.6, medianMs: 60, host: "www.example.com", calls: map[string]float64{"catalog": 0.7, "checkout": 0.3}})
	w.add(&sceneApp{ns: "shop", name: "catalog", want: 3, rps: 6, swing: 0.6, medianMs: 25})
	w.add(&sceneApp{ns: "shop", name: "checkout", want: 2, rps: 3, swing: 0.6, medianMs: 80, calls: map[string]float64{"orders": 0.9}})
	w.add(&sceneApp{ns: "shop", name: "orders", want: 2, rps: 3, swing: 0.6, medianMs: 30})
	w.add(&sceneApp{ns: "shop", name: "cart", want: 1, rps: 1.5, swing: 0.6, medianMs: 20, host: "cart.example.com"})
	w.add(&sceneApp{ns: "ops", name: "report", want: 1, rps: 0.006, medianMs: 120, failing: -1}) // 几分钟才有一个请求
	return w
}

// add 加一个工作负载；集群里原来就有的一开始就都在跑
func (w *sceneWorld) add(a *sceneApp) *sceneApp {
	a.index, a.born, a.revs = len(w.apps), w.born, []time.Time{w.born}
	if a.spread == 0 {
		a.spread = 0.6
	}
	if a.startup == 0 {
		a.startup = 20 * time.Second
	}
	switch {
	case a.failing == 0:
		a.failing = 0.002 // 平时每千个请求失败两个
	case a.failing < 0:
		a.failing = 0
	}
	for range a.want {
		p := w.startPod(a, w.born)
		p.life = func(time.Time) podFace { return running(w.born.Add(time.Minute)) }
	}
	w.apps = append(w.apps, a)
	return a
}

// create 现在新建一个工作负载
func (w *sceneWorld) create(a *sceneApp, now time.Time) *sceneApp {
	want := a.want
	a.want = 0
	w.add(a)
	a.want, a.born, a.revs[0] = want, now, now
	return a
}

// keep 只留这几个工作负载
func (w *sceneWorld) keep(names ...string) {
	w.apps = slices.DeleteFunc(w.apps, func(a *sceneApp) bool { return !slices.Contains(names, a.name) })
}

func (w *sceneWorld) app(name string) *sceneApp {
	return w.apps[slices.IndexFunc(w.apps, func(a *sceneApp) bool { return a.name == name })]
}

func (w *sceneWorld) node(name string) *sceneNode {
	return w.nodes[slices.IndexFunc(w.nodes, func(n *sceneNode) bool { return n.name == name })]
}

// fill 把请求、日志、探测、节点用量生成到 now 所在的那一格
func (w *sceneWorld) fill(now time.Time) {
	now = now.Truncate(sceneSlot)
	if w.filled.IsZero() {
		w.filled = now.Add(-apm.SnapshotWindow)
	}
	for at := w.filled.Add(sceneSlot); !at.After(now); at = at.Add(sceneSlot) {
		w.fillSlot(at)
		w.filled = at
	}
}

func (w *sceneWorld) fillSlot(at time.Time) {
	for _, a := range w.apps {
		wander := a.wander.step(w.rng, 0.08)
		rate := a.rps * daily(at, a.swing) * wander * a.rate.at(at, 1)
		alive, blackhole := w.capacity(a, at)
		busy := 1 + 0.15*(daily(at, a.swing)-1) // 忙的时候慢一点
		s, entry := trafficSlot{}, trafficSlot{}
		switch {
		case alive > 0:
			s = w.slotOf(w.rng, a, at, rate, w.failure(a, at)+blackhole, busy*a.slower.at(at, 1), w.uneven(w.rng, a, at, alive), w.keepOp(a, at))
			entry = s
		case a.host != "": // 一个副本都没有：入口自己回 503
			entry = a.slot(w.rng, at, rate, 1, 0.1, nil)
		}
		s.logErrors = w.seenLogs(a, at, s.errors+poisson(w.rng, 0.1)+poisson(w.rng, a.logErrors.at(at, 0)*sceneSlot.Seconds()))
		if kept := w.sampled.at(at, 1); kept < 1 {
			s = s.sampled(w.rng, kept)
		}
		s, entry = w.arrives(a, at, s, entry)
		if w.collectorStopped {
			s, entry = trafficSlot{}, trafficSlot{}
		}
		if s.last > 0 {
			w.newest.TracesAt = time.Unix(0, s.last)
		}
		a.window.push(s)
		for _, u := range a.uses {
			u.push(w.rng, at, s.calls)
		}
		w.hours.add(a.name, at, s)
		a.entered.push(entry)
		if away := at.After(w.awayFrom) && at.Before(w.awayTo); a.host != "" && !w.collectorStopped && !away {
			w.probeOnce(a, at, alive > 0 && w.rng.Float64() >= w.failure(a, at) && w.cutOff.at(at, 0) == 0)
		}
	}
	if !w.collectorStopped {
		w.newest.MetricsAt = at
	}
	for _, n := range w.nodes {
		n.cpu = min(max(22*daily(at, 0.5)*n.wander.step(w.rng, 0.08)+n.load.at(at, 0)+1.5*w.rng.NormFloat64(), 2), 100)
		n.mem = 55 + 3*(daily(at, 0.5)-1) + 0.4*w.rng.NormFloat64()
	}
}

// capacity 接得了请求的副本数，与请求落到失联节点上（还没被摘掉）的比例
func (w *sceneWorld) capacity(a *sceneApp, now time.Time) (alive int, blackhole float64) {
	lost := 0
	for _, p := range a.pods {
		if !w.serving(p, now) {
			continue
		}
		if w.node(p.node).lostAt.IsZero() {
			alive++
		} else {
			lost++
		}
	}
	if alive+lost == 0 {
		return 0, 0
	}
	return alive, float64(lost) / float64(alive+lost)
}

// failure 它的请求此刻失败的比例：自己的，加上它调用的服务失败、接不了的
func (w *sceneWorld) failure(a *sceneApp, now time.Time) float64 {
	bad := a.fails.at(now, a.failing)
	for _, u := range a.uses {
		bad += u.per * u.on.fails.at(now, 0)
	}
	for _, name := range slices.Sorted(maps.Keys(a.calls)) { // 按名字的顺序加：小数加的先后不同，末位会不同
		callee := w.app(name)
		down := 1.0
		if alive, blackhole := w.capacity(callee, now); alive > 0 {
			down = max(w.failure(callee, now)-callee.failing, 0) + blackhole
		}
		bad += a.calls[name] * down
	}
	return min(bad, 1)
}

func (w *sceneWorld) probeOnce(a *sceneApp, at time.Time, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	code := 200
	if !ok {
		code = 503
	}
	list := append([]probe.Attempt{{At: at.UTC().Format(time.RFC3339), Path: "/", Scheme: "https", StatusCode: code}}, w.attempts[a.host]...)
	if until, ok := w.certs[a.host]; ok && at.After(until) { // 过期了：握手就失败
		list[0].StatusCode, list[0].ErrorType = 0, probe.ErrorCertExpired
	}
	w.attempts[a.host] = list[:min(len(list), probe.MaxFailAfter)]
}

// attach 拼一份快照（flowCluster.extra）
func (w *sceneWorld) attach(snap *cluster.ClusterSnapshot, now time.Time) {
	for _, a := range w.apps {
		if a.inPlace {
			w.reconcileInPlace(a, now)
			continue
		}
		w.reconcile(a, now)
	}
	w.evict(now)
	w.fill(now)
	snap.Telemetry, snap.ProbeExport = cluster.TelemetryClickHouse, cluster.ProbeExportOTLP
	for _, a := range w.apps {
		w.addApp(snap, a, now)
		if a.host != "" {
			snap.Routes = append(snap.Routes, cluster.HostRoute{Host: a.host, Backends: []string{a.ns + "/" + a.name}})
		}
	}
	w.addSyncs(snap)
	for _, e := range w.evicted {
		w.addPod(snap, e.app, e.pod, "ReplicaSet", e.app.owner(e.pod.rev), now)
	}
	for _, n := range w.nodes {
		w.addNode(snap, n, now)
	}
	for _, c := range w.crons {
		c.addTo(snap, now)
	}
	switch {
	case w.justStarted:
		w.justStarted, w.otel = false, nil
		return
	case w.storeDown:
		w.otel = &cluster.OTelSnapshot{}
		for _, kind := range otelSignals {
			w.otel.StaleSignals = append(w.otel.StaleSignals, cluster.StaleKind{Kind: kind, Unavailable: true})
		}
	case w.queriesFail: // 查不了：沿用上一次查到的，并标出是哪几路
		w.otel.StaleSignals, w.otel.Freshness = nil, &cluster.SignalFreshness{}
		for _, kind := range otelSignals {
			w.otel.StaleSignals = append(w.otel.StaleSignals, cluster.StaleKind{Kind: kind, LastSuccessAt: w.otelAt})
		}
	case w.otel == nil || w.otelAt != w.filled:
		w.otel, w.otelAt = w.query(now), w.filled
	}
	otel := *w.otel
	otel.APMServices = slices.Clone(otel.APMServices)
	snap.OTel = &otel
	snap.Middleware = w.middlewareReport(now)
}

// evict 失联太久的节点：上面的 Pod 赶走，由各自的控制器在别处重建
func (w *sceneWorld) evict(now time.Time) {
	for _, n := range w.nodes {
		if !n.markedLost(now) || now.Sub(n.lostAt) < nodeGrace+nodeEvict {
			continue
		}
		w.drain(n.name, now)
	}
}

// drain 这台上的 Pod 都开始删除
func (w *sceneWorld) drain(node string, now time.Time) {
	for _, a := range w.apps {
		if a.daemon { // DaemonSet 的不赶：腾空时跳过它，失联的节点上它也留着
			continue
		}
		for _, p := range a.pods {
			if p.node == node && p.leaving.IsZero() {
				p.leaving = now
			}
		}
	}
}

func (w *sceneWorld) addNode(snap *cluster.ClusterSnapshot, n *sceneNode, now time.Time) {
	status, since := "True", n.readySince
	if n.markedLost(now) {
		status, since = "Unknown", n.lostAt.Add(nodeGrace)
	}
	node := cluster.Node{Summary: cluster.NodeSummary{Name: n.name, Ready: status, Schedulable: !n.cordoned, CreationTime: w.born}, Spec: cluster.NodeSpec{Unschedulable: n.cordoned},
		Conditions: []cluster.NodeCondition{{Type: "Ready", Status: status, LastTransitionTime: since, LastHeartbeatTime: n.heartbeat(now)}}}
	if n.lostAt.IsZero() {
		node.Metrics = &cluster.NodeResourceUsage{CPU: cluster.NodeResourceMetric{UtilPct: n.cpu}, Memory: cluster.NodeResourceMetric{UtilPct: n.mem}}
	}
	if n.fullDisk && node.Metrics != nil {
		node.Metrics.Pressure.DiskPressure = true
		node.Conditions = append(node.Conditions, cluster.NodeCondition{Type: "DiskPressure", Status: "True", Reason: "KubeletHasDiskPressure"})
	}
	snap.Nodes = append(snap.Nodes, node)
}
