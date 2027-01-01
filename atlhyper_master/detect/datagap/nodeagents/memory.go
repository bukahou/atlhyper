// Package nodeagents 各台节点上的 Agent 断没断：断了的那台，CPU、内存、磁盘的读数和容器日志都没有了，上面的应用照常。
//
// 只看装了这一层的集群（Station 在快照里说明）；没有这一层的旧结构不判。每份快照判一次，只在内存里：
// 主控重启、Station 断过一阵、监控数据整个断着的，都从看得清楚的那一刻重新算，不拿没看见的那段凑数。
// 节点自己没了（没就绪、被封锁）的不算：那台的事件里会说
package nodeagents

import (
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/model_v3/cluster"
)

const (
	// TellAfter 断满这么久才告诉人：换 Agent 一般只断一两分钟
	TellAfter = 15 * time.Minute
	// watchGap 前后两份快照隔得超过它，中间那段不知道，从头算
	watchGap = 2 * time.Minute
)

// Node 一台节点上的 Agent 此刻怎么样
type Node struct {
	Name string
	// GoneSince 从什么时候起一直看着它没有读数；有读数、或说不准的为零
	GoneSince time.Time
	// LastAt 最近一次有读数的时刻；主控启动以来没见过为零
	LastAt time.Time
	// Unsure 这会儿说不准（节点没就绪、被封锁，监控数据整个断着）：不当它断了，也不当它回来了
	Unsure bool
}

type clusterNodes struct {
	judgedAt time.Time
	nodes    map[string]*Node
}

// Memory 各集群各台节点（并发安全）。满足 processor.SnapshotEnricher（只看，不改快照）
type Memory struct {
	mu       sync.Mutex
	clusters map[string]*clusterNodes
}

// NewMemory 创建一个空的 Memory
func NewMemory() *Memory { return &Memory{clusters: map[string]*clusterNodes{}} }

// EnrichSnapshot 快照进 DataHub 之前看一遍
func (m *Memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	m.Observe(clusterID, snap, time.Now())
}

// Observe 收下一份快照；now 是主控收到它的时刻
func (m *Memory) Observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) {
	if m == nil || snap == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if snap.OTel == nil {
		return // 这一份没带：等下一份
	}
	if !snap.OTel.NodeAgentsInstalled {
		delete(m.clusters, clusterID)
		return
	}
	c := m.clusters[clusterID]
	if c == nil {
		c = &clusterNodes{nodes: map[string]*Node{}}
		m.clusters[clusterID] = c
	}
	blind := now.Sub(c.judgedAt) > watchGap || !nodesTold(snap) // 刚才那段没看见，或这一份说不准
	c.judgedAt = now
	reported := map[string]bool{}
	for i := range snap.OTel.MetricsNodes {
		reported[snap.OTel.MetricsNodes[i].NodeName], reported[snap.OTel.MetricsNodes[i].NodeIP] = true, true
	}
	here := map[string]bool{}
	for i := range snap.Nodes {
		k8s := &snap.Nodes[i]
		name := k8s.GetName()
		if os := k8s.Info.OperatingSystem; os != "" && os != "linux" {
			continue // Agent 只装在 Linux 上
		}
		here[name] = true
		n := c.nodes[name]
		if n == nil {
			n = &Node{Name: name}
			c.nodes[name] = n
		}
		switch {
		case reported[name] || k8s.Addresses.InternalIP != "" && reported[k8s.Addresses.InternalIP]:
			n.GoneSince, n.LastAt, n.Unsure = time.Time{}, now, false
		case blind || !k8s.IsReady() || k8s.Spec.Unschedulable:
			n.GoneSince, n.Unsure = time.Time{}, true
		default:
			if n.GoneSince.IsZero() {
				n.GoneSince = now
			}
			n.Unsure = false
		}
	}
	maps.DeleteFunc(c.nodes, func(name string, _ *Node) bool { return !here[name] })
}

// nodesTold 这一份说得出哪些节点有读数：节点指标这一路查到了（一台都没有的，Station 另外标明），监控数据本身在来
func nodesTold(snap *cluster.ClusterSnapshot) bool {
	otel := snap.OTel
	if slices.ContainsFunc(otel.StaleSignals, func(k cluster.StaleKind) bool { return k.Kind == cluster.OTelSignalNodeMetrics }) {
		return false
	}
	if f := otel.Freshness; f != nil && !f.MetricsAt.IsZero() && snap.FetchedAt.Sub(f.MetricsAt) > telemetrygap.StaleAfter {
		return false // 整个断着的另说（监控数据断了）
	}
	return len(otel.MetricsNodes) > 0 || otel.NodeMetricsOverdue
}

// Current 这个集群各台节点，按名字排；没有装这一层、好一阵没有新快照的为 nil
func (m *Memory) Current(clusterID string, now time.Time) (list []Node) {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clusters[clusterID]
	if c == nil || now.Sub(c.judgedAt) > watchGap {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(c.nodes)) {
		list = append(list, *c.nodes[name])
	}
	return list
}
