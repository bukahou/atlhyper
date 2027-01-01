package platformhealth

import (
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// holdUnknown 出事之后查不到了（Agent 刚重启、目标都换了、节点指标断了），上一次的判断最多接着用多久：
// 查不到不等于好了；再久就放手，按平时的规则恢复
const holdUnknown = 10 * time.Minute

// keepEnded 好了的那几处记多久：比归组要认的那一阵长就行
const keepEnded = time.Hour

// Tracker 各集群最近一次的判断（并发安全）：引擎每份快照推进一次，页面与 AI 读
type Tracker struct {
	now      func() time.Time
	mu       sync.RWMutex
	clusters map[string]*clusterState
}

type clusterState struct {
	disks *diskBook
	view  model.PlatformHealth
	// observedAt 最近一次收到这个集群的快照（Master 的时钟）
	observedAt time.Time
	// active 正在出事的：对象 + 指标 → 那一处；seenAt 最近一次真查到它不正常的时刻
	active map[faultKey]*trackedFault
	// ended 刚好了的那几处：归组还要认它一阵
	ended map[faultKey]endedFault
	// dnsSubject 见 round.dnsSubject
	dnsSubject string
	// answered 见 round.answered；只留现在还在的地址
	answered map[string]bool
	// datastore 见 round.datastore
	datastore bool
}

// noteAnswered 记下答过的地址
func (st *clusterState) noteAnswered(checks *cluster.PlatformChecks) {
	next := map[string]bool{}
	for _, list := range [][]cluster.EndpointCheck{checks.Etcd, checks.DNS} {
		for _, c := range list {
			if key := endpointKey(c); c.LastOKAt != nil || st.answered[key] {
				next[key] = true
			}
		}
	}
	st.answered = next
}

type faultKey struct{ subject, metric string }

type trackedFault struct {
	fault  aiops.PlatformFault
	seenAt time.Time
}

type endedFault struct {
	fault aiops.PlatformFault
	at    time.Time
}

// NewTracker 创建一个空的 Tracker
func NewTracker() *Tracker { return &Tracker{now: time.Now, clusters: map[string]*clusterState{}} }

// Observe 见 Watcher
func (t *Tracker) Observe(clusterID string, snap *cluster.ClusterSnapshot, recovering map[string]bool, now time.Time) []aiops.PlatformFault {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.clusters[clusterID]
	if st == nil {
		st = &clusterState{disks: newDiskBook(), active: map[faultKey]*trackedFault{}, ended: map[faultKey]endedFault{}}
		t.clusters[clusterID] = st
	}
	if snap.Platform != nil {
		if known := dnsWorkload(snap, snap.Platform.DNS); known != "" {
			st.dnsSubject = known
		}
		if !snap.Platform.CheckedAt.IsZero() { // 刚启动、还没查完第一轮的那份是空的：不拿它去清
			st.noteAnswered(snap.Platform)
		}
	}
	r := newRound(snap, recovering, now)
	if len(snap.Nodes) > 0 { // 节点列表这一轮没采到时照上一次认的
		st.datastore = cluster.UsesDatastore(snap.Nodes)
	}
	r.dnsSubject, r.answered, r.datastore = st.dnsSubject, st.answered, st.datastore
	network, etcd, dns := judgeChecks(r)
	var measured map[string]bool
	if snap.OTel != nil {
		measured = nodesWithDisks(snap.OTel.MetricsNodes, r.agentNow())
		st.disks.observe(diskReadings(snap.OTel.MetricsNodes, r.agentNow()))
	}
	disk := st.disks.judgeDisk(r, measured)

	st.view, st.observedAt = viewOf(snap, network, disk, etcd, dns), now
	st.view.Drops = viewDrops(r)
	if snap.Platform == nil { // 旧版 Agent：磁盘慢只写在页面上，事件检测的结果与以前一样
		disk = verdict{unknown: true}
	}
	return st.advance(map[string]verdict{aiops.MetricPodNetwork: network, aiops.MetricDiskWrite: disk, r.names().metric: etcd, aiops.MetricClusterDNS: dns}, now)
}

// advance 用这一轮的判断更新正在出事的几处，返回这一轮的（查不到、接着用上一次的标 Held）
func (st *clusterState) advance(verdicts map[string]verdict, now time.Time) []aiops.PlatformFault {
	next := map[faultKey]*trackedFault{}
	for _, v := range verdicts {
		for _, f := range v.faults {
			key := faultKey{f.SubjectKey, f.Metric}
			if had := next[key]; had != nil && had.fault.Risk >= f.Risk {
				continue // 同一台节点上几块盘都慢：留最重的那一处
			}
			next[key] = &trackedFault{fault: f, seenAt: now}
		}
	}
	for key, had := range st.active {
		if next[key] != nil {
			if had.fault.Since.Before(next[key].fault.Since) {
				next[key].fault.Since = had.fault.Since // 中间断过一会儿：起点不往后挪
			}
			continue
		}
		v := verdicts[key.metric]
		if (v.unknown || v.unknownNodes[had.fault.Node]) && now.Sub(had.seenAt) < holdUnknown {
			had.fault.Held = true
			next[key] = had
		}
	}
	for key, had := range st.active {
		if had.fault.NodeTrouble() {
			st.ended[key] = endedFault{fault: had.fault, at: now}
		}
	}
	st.active = next
	out := make([]aiops.PlatformFault, 0, len(next))
	for key, tf := range next {
		out = append(out, tf.fault)
		delete(st.ended, key)
	}
	for key, e := range st.ended {
		if now.Sub(e.at) > keepEnded {
			delete(st.ended, key)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SubjectKey != out[j].SubjectKey {
			return out[i].SubjectKey < out[j].SubjectKey
		}
		return out[i].Metric < out[j].Metric
	})
	return out
}

// NodeTroubles 见 Watcher。一台节点有几处时都列：磁盘排在最前（盘慢会拖慢 etcd、再拖乱网络，反过来不会），
// 其余按从什么时候开始；同时的按名字
func (t *Tracker) NodeTroubles(clusterID string, within time.Duration, now time.Time) []aiops.PlatformFault {
	t.mu.RLock()
	defer t.mu.RUnlock()
	st := t.clusters[clusterID]
	if st == nil {
		return nil
	}
	var out []aiops.PlatformFault
	for _, tf := range st.active {
		if tf.fault.NodeTrouble() {
			out = append(out, tf.fault)
		}
	}
	for _, e := range st.ended {
		if now.Sub(e.at) <= within {
			out = append(out, e.fault)
		}
	}
	sort.Slice(out, func(i, j int) bool { return leads(out[i], out[j]) })
	return out
}

func leads(a, b aiops.PlatformFault) bool {
	if da, db := a.Metric == aiops.MetricDiskWrite, b.Metric == aiops.MetricDiskWrite; da != db {
		return da
	}
	if !a.Since.Equal(b.Since) {
		return a.Since.Before(b.Since)
	}
	return a.Node < b.Node
}

// View 见 Reader。很久没有新快照（Agent 停了、连不上 Master）时四行都是不知道：最后一次正常不等于现在正常
func (t *Tracker) View(clusterID string) model.PlatformHealth {
	t.mu.RLock()
	defer t.mu.RUnlock()
	st := t.clusters[clusterID]
	if st == nil {
		return noSnapshotView()
	}
	view := st.view
	if age := t.now().Sub(st.observedAt); age > checksStaleAfter {
		view.Tone, view.Rows = model.ToneUnknown, allUnknown(model.NewPhrase(model.PlatformUnknownStale, map[string]any{"minutes": int(age.Minutes())}))
		if view.Drops != nil {
			view.Drops = dropsWithoutData()
		}
		return view
	}
	view.Rows = append([]model.PlatformRow(nil), st.view.Rows...)
	return view
}

func viewOf(snap *cluster.ClusterSnapshot, network, disk, etcd, dns verdict) model.PlatformHealth {
	view := model.PlatformHealth{Rows: []model.PlatformRow{network.row, disk.row, etcd.row, dns.row}}
	if c := snap.Platform; c != nil {
		view.FromNode = c.FromNode
		if !c.CheckedAt.IsZero() {
			at := c.CheckedAt.UTC().Format(time.RFC3339)
			view.CheckedAt = &at
		}
	}
	view.Tone = worstTone(view.Rows)
	return view
}

func noSnapshotView() model.PlatformHealth {
	return model.PlatformHealth{Tone: model.ToneUnknown, Rows: allUnknown(model.NewPhrase(model.PlatformUnknownNoSnapshot, nil))}
}

func allUnknown(why model.Phrase) []model.PlatformRow {
	rows := make([]model.PlatformRow, 0, len(model.PlatformRowKeys))
	for _, key := range model.PlatformRowKeys {
		rows = append(rows, unknownRow(key, why))
	}
	return rows
}
