// Package nodedown 节点不就绪或重启当根因：按快照里节点的 Ready 条件与变更记录器比出来的重启，判这一轮哪些节点「出事」。
// 节点不就绪时算，回来（Ready 回到 True）后再算 model.NodeDownSettleSeconds：状态机要风险持续一段时间才开事件，
// 不就绪只有一两分钟、或事后才知道重启过时，也要开得出以节点为主体的那一起。
//
// 这里只给 AIOps 引擎：节点的风险直接交给状态机（不经风险评分，否则会顺着依赖图传给这台节点上所有的 Pod），
// 归组按这里认的节点（detect/aiops/cogroup 的节点规则）
package nodedown

import (
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 节点这一段是怎么出事的（证据的原因码）
const (
	ReasonNotReady = "not_ready" // 不就绪（Ready 条件不是 True），没看到重启
	ReasonRebooted = "rebooted"  // 重启过（开机编号 / 内核变了）
)

// settle 回来后再算多久；lateReboot 重启回来多久之内才比出来的还开一段（主控与节点一起重启、晚起来的情形），更早的只记变更
const (
	settle     = time.Duration(model.NodeDownSettleSeconds) * time.Second
	lateReboot = time.Duration(model.NodeGroupWindowSeconds) * time.Second
	groupAfter = time.Duration(model.NodeGroupWindowSeconds) * time.Second
)

// Episode 一台节点的一段「不就绪或重启」
type Episode struct {
	Node string
	// Since 不就绪的起点（Ready 条件变化的时刻）；只知道重启时是重启后回来的时刻
	Since time.Time
	// BackAt 回来（Ready 回到 True）的时刻；还没回来为零
	BackAt time.Time
	// Reboot 这一段里节点重启过（变更记录器比出来的）；没看到重启为 nil
	Reboot *aiops.NodeReboot
	// Cordoned 开始不就绪（或重启）的那一刻它封锁着：人在维护它。之后解封、之后才封锁都不改
	Cordoned bool
	// noticed 这里知道它回来（或重启过）的时刻：主控自己晚起来、过了一阵才比出重启时，从知道起再算 settle
	noticed time.Time
}

// Reason 原因码：看到重启的算重启，否则是不就绪
func (e Episode) Reason() string {
	if e.Reboot != nil {
		return ReasonRebooted
	}
	return ReasonNotReady
}

// active 这一刻还算不算：没回来，或回来（知道它回来）不到 settle
func (e Episode) active(now time.Time) bool {
	if e.BackAt.IsZero() {
		return true
	}
	from := e.BackAt
	if e.noticed.After(from) {
		from = e.noticed
	}
	return now.Sub(from) <= settle
}

// Detail 证据与时间线里的一句（给人看；程序按 Reason 判）
func (e Episode) Detail() string {
	switch {
	case e.Reboot != nil && e.Reboot.KernelChanged():
		return "节点重启过（内核 " + e.Reboot.KernelFrom + " → " + e.Reboot.KernelTo + "）"
	case e.Reboot != nil && e.Reboot.KernelTo != "":
		return "节点重启过（内核没变：" + e.Reboot.KernelTo + "）"
	case e.Reboot != nil:
		return "节点重启过"
	case !e.BackAt.IsZero():
		return "节点不就绪后已回来（Ready 条件回到 True）"
	}
	return "节点不就绪（Ready 条件不是 True）"
}

// Tracker 各集群各节点正在算的那一段（并发安全）
type Tracker struct {
	mu       sync.Mutex
	episodes map[string]map[string]*Episode // 集群 → 节点 → 这一段
	// handled 集群 → 节点 → 已经接过的最近一次重启（回来的时刻）：同一次重启会反复给进来，算完的不再开一段
	handled map[string]map[string]time.Time
	// ended 集群 → 节点 → 刚算完的那一段与算完的时刻：归组还要认它一阵（重启后才慢慢出问题的对象也归到节点下）
	ended map[string]map[string]endedEpisode
	// cordoned 集群 → 节点 → 最近一次看到它封锁着的时刻
	cordoned map[string]map[string]time.Time
}

type endedEpisode struct {
	episode Episode
	at      time.Time
}

// NewTracker 创建一个空的 Tracker
func NewTracker() *Tracker {
	return &Tracker{episodes: map[string]map[string]*Episode{}, handled: map[string]map[string]time.Time{}, ended: map[string]map[string]endedEpisode{},
		cordoned: map[string]map[string]time.Time{}}
}

// Observe 按这一份快照与最近的重启更新这个集群各节点，返回这一轮还算「出事」的（按节点名排）。
// reboots 是变更记录器比出来的、最近一段时间里回来的重启（同一次重启会反复给进来：已经算完的不再开一段）
func (t *Tracker) Observe(clusterID string, snap *cluster.ClusterSnapshot, reboots []aiops.NodeReboot, now time.Time) []Episode {
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := t.episodes[clusterID]
	next := map[string]*Episode{}
	if t.handled[clusterID] == nil {
		t.handled[clusterID] = map[string]time.Time{}
	}
	handled, cordoned := t.handled[clusterID], t.seeCordoned(clusterID, snap, now)
	rebootOf := map[string]aiops.NodeReboot{}
	for _, rb := range reboots {
		if last, ok := rebootOf[rb.Node]; !ok || rb.At.After(last.At) {
			rebootOf[rb.Node] = rb
		}
	}
	shift := clockdiff.Shift(snap.FetchedAt, now)
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		name := n.Summary.Name
		ep := prev[name]
		ready, changedAt := readyOf(n, now, shift)
		if !ready {
			if ep == nil || !ep.BackAt.IsZero() {
				ep = &Episode{Node: name, Since: changedAt, Cordoned: cordonedAt(cordoned[name], changedAt)}
			}
		} else if ep != nil && ep.BackAt.IsZero() {
			ep.BackAt, ep.noticed = changedAt, now
		}
		if rb, ok := rebootOf[name]; ok && !handled[name].Equal(rb.At) && now.Sub(rb.At) <= lateReboot {
			handled[name] = rb.At
			if ep == nil {
				ep = &Episode{Node: name, Since: rb.At, BackAt: rb.At, Cordoned: cordonedAt(cordoned[name], rb.At)}
			} else if !ep.BackAt.IsZero() && ep.BackAt.Before(rb.At) {
				ep.BackAt = rb.At
			}
			r := rb
			ep.Reboot, ep.noticed = &r, now
		}
		if ep != nil && ep.active(now) {
			next[name] = ep
		}
	}
	if t.ended[clusterID] == nil {
		t.ended[clusterID] = map[string]endedEpisode{}
	}
	for name, ep := range prev {
		if _, still := next[name]; !still {
			t.ended[clusterID][name] = endedEpisode{episode: *ep, at: now}
		}
	}
	for name, e := range t.ended[clusterID] {
		if _, again := next[name]; again || now.Sub(e.at) > groupAfter {
			delete(t.ended[clusterID], name)
		}
	}
	t.episodes[clusterID] = next
	return sortedCopies(next)
}

// ForGrouping 归组认哪些节点出了事：正在算的，与算完不到 model.NodeGroupWindowSeconds 的（节点名 → 那一段）
func (t *Tracker) ForGrouping(clusterID string, now time.Time) map[string]Episode {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]Episode{}
	for name, e := range t.ended[clusterID] {
		if now.Sub(e.at) <= groupAfter {
			out[name] = e.episode
		}
	}
	for name, ep := range t.episodes[clusterID] {
		out[name] = *ep
	}
	return out
}

// readyOf Ready 条件是不是 True、最近一次变化的时刻（主控的钟：集群写的加上 shift；缺了或晚于现在时按现在算）
func readyOf(n *cluster.Node, now time.Time, shift time.Duration) (bool, time.Time) {
	for _, c := range n.Conditions {
		if c.Type != "Ready" {
			continue
		}
		at := c.LastTransitionTime.Add(shift)
		if c.LastTransitionTime.IsZero() || at.After(now) {
			at = now
		}
		return c.Status == "True", at
	}
	return n.IsReady(), now
}

func sortedCopies(m map[string]*Episode) []Episode {
	out := make([]Episode, 0, len(m))
	for _, ep := range m {
		out = append(out, *ep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node < out[j].Node })
	return out
}
