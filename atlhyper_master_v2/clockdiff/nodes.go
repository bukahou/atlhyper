package clockdiff

import (
	"maps"
	"slices"
	"time"

	"AtlHyper/model_v3/cluster"
)

// nodes.go 一台节点的时钟与别的机器差多少。
//
// 各台的 kubelet 每隔几分钟用自己的钟写一次「我还在」（节点就绪条件的 LastHeartbeatTime），快照里本来就有。
// 新写的一次头一回在快照里看到时，它与快照的采集时刻差的就是两边的钟（另加不到一份快照的间隔）。
// 差了的那台，上面的应用记日志、链路时写的时刻都差这么多

const (
	// samplesKept 每台留最近几次；要连着两次都差才算
	samplesKept = 3
	samplesNeed = 2
	// sampleGap 前后两份快照隔得超过它，不知道心跳是什么时候写进来的，这一次不量
	sampleGap = time.Minute
	// sampleStale 这么久没有新的心跳（节点失联、快照断了）：以前量的不作数
	sampleStale = 30 * time.Minute
	// enoughNodes 至少这么多台时按中间那台算谁差了；不够时与主控的钟比
	enoughNodes = 3
)

// NodeDiff 一台节点的时钟比别的机器慢多少（负 = 快），从什么时候看出来的；差不到 Noticeable 的后两项为零
type NodeDiff struct {
	Node   string
	Behind time.Duration
	Since  time.Time
}

// Off 差过 Noticeable
func (d NodeDiff) Off() bool { return !d.Since.IsZero() }

type nodeClock struct {
	heartbeat time.Time // 上一次看到的心跳
	seenAt    time.Time // 什么时候看到它换的（快照的采集时刻）
	samples   []time.Duration
}

// nodeClocks 一个集群里的各台
type nodeClocks struct {
	fetched time.Time // 上一份快照的采集时刻
	nodes   map[string]*nodeClock
	off     map[string]NodeDiff
}

func readyHeartbeat(n *cluster.Node) time.Time {
	for _, c := range n.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return c.LastHeartbeatTime
		}
	}
	return time.Time{}
}

// observe 收下一份快照；clusterBehind 是整个集群的钟比主控慢多少（差不到 Noticeable 的为零），now 是主控的时刻
func (c *nodeClocks) observe(nodes []cluster.Node, fetched time.Time, clusterBehind time.Duration, now time.Time) {
	gap := fetched.Sub(c.fetched)
	c.fetched = fetched
	if c.nodes == nil {
		c.nodes = map[string]*nodeClock{}
	}
	here := map[string]bool{}
	for i := range nodes {
		name, heartbeat := nodes[i].GetName(), readyHeartbeat(&nodes[i])
		if heartbeat.IsZero() {
			continue
		}
		here[name] = true
		n := c.nodes[name]
		if n == nil {
			c.nodes[name] = &nodeClock{heartbeat: heartbeat, seenAt: fetched}
			continue
		}
		if heartbeat.Equal(n.heartbeat) {
			continue
		}
		n.heartbeat, n.seenAt = heartbeat, fetched
		if gap > 0 && gap <= sampleGap {
			n.samples = append(n.samples, fetched.Sub(heartbeat))
			n.samples = n.samples[max(0, len(n.samples)-samplesKept):]
		} else {
			n.samples = nil
		}
	}
	maps.DeleteFunc(c.nodes, func(name string, n *nodeClock) bool { return !here[name] || fetched.Sub(n.seenAt) > sampleStale })
	c.judge(clusterBehind, now)
}

// judge 哪几台差过 Noticeable
func (c *nodeClocks) judge(clusterBehind time.Duration, now time.Time) {
	known := map[string][]time.Duration{}
	var middle []time.Duration
	for name, n := range c.nodes {
		if len(n.samples) >= samplesNeed {
			known[name] = n.samples[len(n.samples)-samplesNeed:]
			middle = append(middle, slices.Min(known[name]))
		}
	}
	base := -clusterBehind
	if len(middle) >= enoughNodes {
		slices.Sort(middle)
		base = middle[len(middle)/2]
	}
	off := map[string]NodeDiff{}
	for name, samples := range known {
		if len(known) < 2 { // 只有一台：和主控差多少另说（Memory.Current）
			continue
		}
		apart := func(one time.Duration) bool { return (one - base).Abs() > Noticeable }
		if behind := slices.Min(samples) - base; !slices.ContainsFunc(samples, func(one time.Duration) bool { return !apart(one) || (one > base) != (samples[0] > base) }) {
			d := NodeDiff{Node: name, Behind: behind, Since: now}
			if had, ok := c.off[name]; ok {
				d.Since = had.Since
			}
			off[name] = d
		}
	}
	if len(off) == len(known) { // 台台都差着：是整个集群与主控的事（Memory.Current）
		off = nil
	}
	c.off = off
}

// Nodes 这个集群里量得出时钟的各台，按名字排；差没差见 Off
func (m *Memory) Nodes(clusterID string) (list []NodeDiff) {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.nodes[clusterID]
	if c == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(c.nodes)) {
		if off, ok := c.off[name]; ok {
			list = append(list, off)
		} else if len(c.nodes[name].samples) >= samplesNeed {
			list = append(list, NodeDiff{Node: name})
		}
	}
	return list
}

// observeNodes 收下一份快照里各台的心跳；now 是主控收到它的时刻
func (m *Memory) observeNodes(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) {
	if m == nil || snap.FetchedAt.IsZero() || len(snap.Nodes) == 0 {
		return
	}
	shift := m.ShiftOf(clusterID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nodes == nil {
		m.nodes = map[string]*nodeClocks{}
	}
	if m.nodes[clusterID] == nil {
		m.nodes[clusterID] = &nodeClocks{}
	}
	m.nodes[clusterID].observe(snap.Nodes, snap.FetchedAt, shift, now)
}
