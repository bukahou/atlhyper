// atlhyper_master_v2/aiops/correlator/query.go
// 依赖图管理 + BFS 遍历查询 + calls 边缓存
package correlator

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/common/logger"
)

var corrLog = logger.Module("Correlator")

// calls 边缓存的查询窗口（aiops.CallsIdleAfter）：最后一次观察到流量后 1 小时内算最近有调用；
// 超过的两端都还在时留在图上、标「最近没调用」（不参与风险传播），一端已不在时清掉
const defaultEdgeTTL = aiops.CallsIdleAfter

// callsEdgeEntry 缓存的 calls 边（service → service 调用关系）
type callsEdgeEntry struct {
	srcKey       string
	dstKey       string
	srcNamespace string
	srcName      string
	dstNamespace string
	dstName      string
	lastSeen     time.Time
}

// Correlator 依赖图管理器
type Correlator struct {
	mu     sync.RWMutex
	graphs map[string]*aiops.DependencyGraph // clusterID -> graph

	// calls 边缓存: 低流量时 delta=0 导致 calls 边消失，缓存保持已知的调用关系
	edgeCache map[string]map[string]*callsEdgeEntry // clusterID -> (from|to -> entry)
	edgeTTL   time.Duration
	now       func() time.Time
}

// NewCorrelator 创建依赖图管理器
func NewCorrelator() *Correlator {
	return &Correlator{
		graphs:    make(map[string]*aiops.DependencyGraph),
		edgeCache: make(map[string]map[string]*callsEdgeEntry),
		edgeTTL:   defaultEdgeTTL,
		now:       time.Now,
	}
}

// Update 更新指定集群的依赖图
//
// 除了存储新图外，还维护 calls 边缓存：
//  1. 从新图中提取 calls 边更新缓存的 lastSeen：边带了 LastSeen（拓扑沿用上一份、从库里恢复的图）按它记，没带按现在记；
//     只往后推、不往前拉（上游重报同一份旧拓扑不续期）
//  2. 将缓存中不在新图里的 calls 边注入新图（补充低流量丢失的调用关系）；一端已不在且过了查询窗口的清掉
//  3. 新图里每条 calls 边写上 LastSeen，超过查询窗口没见到的标 Idle（最近没调用）
func (c *Correlator) Update(clusterID string, newGraph *aiops.DependencyGraph) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()

	// 初始化集群边缓存
	if c.edgeCache[clusterID] == nil {
		c.edgeCache[clusterID] = make(map[string]*callsEdgeEntry)
	}
	cache := c.edgeCache[clusterID]

	// 1. 从新图中提取 calls 边，更新缓存 lastSeen
	currentCalls := make(map[string]bool)
	for _, edge := range newGraph.Edges {
		if edge.Type != "calls" {
			continue
		}
		eKey := edge.From + "|" + edge.To
		currentCalls[eKey] = true

		seen := now
		if edge.LastSeen != nil {
			seen = *edge.LastSeen
		}
		if prev := cache[eKey]; prev != nil && prev.lastSeen.After(seen) {
			seen = prev.lastSeen
		}
		entry := &callsEdgeEntry{
			srcKey:   edge.From,
			dstKey:   edge.To,
			lastSeen: seen,
		}
		if srcNode := newGraph.Nodes[edge.From]; srcNode != nil {
			entry.srcNamespace = srcNode.Namespace
			entry.srcName = srcNode.Name
		}
		if dstNode := newGraph.Nodes[edge.To]; dstNode != nil {
			entry.dstNamespace = dstNode.Namespace
			entry.dstName = dstNode.Name
		}
		cache[eKey] = entry
	}

	// 2. 注入缓存中未过期且不在新图中的 calls 边。服务实体键带上环境之前缓存的边（端点是不带环境的旧键），
	// 新图里这个（命名空间，服务名）只有一个带环境的实体时换到它上面，免得旧键作为没有数据的实体留在图里
	injected := 0
	byName := envKeyedServices(newGraph)
	moved := map[string]*callsEdgeEntry{}
	for eKey, entry := range cache {
		if src, dst := rekeyLegacy(newGraph, byName, entry.srcKey), rekeyLegacy(newGraph, byName, entry.dstKey); src != entry.srcKey || dst != entry.dstKey {
			delete(cache, eKey) // 换到新键上：新图里已有这条边就不再补；没有的话下面按新键补，缓存按新键记（循环结束后放回）
			rekeyed := *entry
			rekeyed.srcKey, rekeyed.dstKey = src, dst
			eKey = src + "|" + dst
			if currentCalls[eKey] || cache[eKey] != nil || moved[eKey] != nil {
				continue
			}
			entry = &rekeyed
			moved[eKey] = entry
		}
		if currentCalls[eKey] {
			continue
		}

		expired := now.Sub(entry.lastSeen) > c.edgeTTL
		if expired {
			// 过期且两端服务已从集群中消失 → 清理
			// 两端仍存在说明服务还活着，只是暂时无流量，保留缓存
			srcExists := newGraph.Nodes[entry.srcKey] != nil
			dstExists := newGraph.Nodes[entry.dstKey] != nil
			if !srcExists || !dstExists {
				delete(cache, eKey)
				continue
			}
		}

		// 确保两端节点存在
		newGraph.AddNode(entry.srcKey, "service", entry.srcNamespace, entry.srcName, nil)
		newGraph.AddNode(entry.dstKey, "service", entry.dstNamespace, entry.dstName, nil)
		newGraph.AddEdge(entry.srcKey, entry.dstKey, "calls", 1.0)
		injected++
	}

	for k, e := range moved {
		cache[k] = e
	}

	for _, edge := range newGraph.Edges {
		if edge.Type != "calls" {
			continue
		}
		if entry := cache[edge.From+"|"+edge.To]; entry != nil {
			seen := entry.lastSeen
			edge.LastSeen = &seen
			edge.Idle = now.Sub(seen) > c.edgeTTL
		}
	}

	// 注入了边、或有边标了最近没调用，邻接表都要按在用的边重建（构建时建的那份里还有这些边）
	newGraph.RebuildIndex()
	if injected > 0 {
		corrLog.Debug("注入缓存 calls 边", "cluster", clusterID, "injected", injected, "cacheSize", len(cache))
	}

	c.graphs[clusterID] = newGraph
}

// GetGraph 返回指定集群的完整依赖图
func (c *Correlator) GetGraph(clusterID string) *aiops.DependencyGraph {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.graphs[clusterID]
}

// ListClusters 返回所有集群 ID
func (c *Correlator) ListClusters() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ids := make([]string, 0, len(c.graphs))
	for id := range c.graphs {
		ids = append(ids, id)
	}
	return ids
}

// Trace 从指定实体出发，BFS 遍历上游或下游链路
func (c *Correlator) Trace(clusterID, fromKey, direction string, maxDepth int) *aiops.TraceResult {
	c.mu.RLock()
	defer c.mu.RUnlock()

	graph := c.graphs[clusterID]
	if graph == nil {
		return &aiops.TraceResult{}
	}

	if maxDepth <= 0 {
		maxDepth = 10
	}

	visited := make(map[string]bool)
	result := &aiops.TraceResult{
		Nodes: make([]*aiops.GraphNode, 0),
		Edges: make([]*aiops.GraphEdge, 0),
	}

	type bfsItem struct {
		key   string
		depth int
	}
	queue := []bfsItem{{fromKey, 0}}

	// 预建边索引，避免 O(N) 遍历；最近没调用的边不走（与邻接表一致）
	edgeIndex := make(map[string][]*aiops.GraphEdge)
	for _, edge := range graph.Edges {
		if !edge.InUse() {
			continue
		}
		if direction == "downstream" {
			edgeIndex[edge.From] = append(edgeIndex[edge.From], edge)
		} else {
			edgeIndex[edge.To] = append(edgeIndex[edge.To], edge)
		}
	}

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		if visited[current.key] || current.depth > maxDepth {
			continue
		}
		visited[current.key] = true

		if node, ok := graph.Nodes[current.key]; ok {
			result.Nodes = append(result.Nodes, node)
		}

		if current.depth > result.Depth {
			result.Depth = current.depth
		}

		// 根据方向选择邻接表
		var neighbors []string
		if direction == "downstream" {
			neighbors = graph.Adjacency()[current.key]
		} else {
			neighbors = graph.Reverse()[current.key]
		}

		for _, neighbor := range neighbors {
			if visited[neighbor] {
				continue
			}
			queue = append(queue, bfsItem{neighbor, current.depth + 1})

			// 收集边
			for _, edge := range edgeIndex[current.key] {
				if direction == "downstream" && edge.To == neighbor {
					result.Edges = append(result.Edges, edge)
				} else if direction != "downstream" && edge.From == neighbor {
					result.Edges = append(result.Edges, edge)
				}
			}
		}
	}

	return result
}

// envKeyedServices 图里带环境的服务实体，按（命名空间，服务名）归：旧键换新键用
func envKeyedServices(g *aiops.DependencyGraph) map[[2]string][]string {
	out := map[[2]string][]string{}
	for key := range g.Nodes {
		if id, ok := aiops.ParseServiceKey(key); ok && id.Env != "" {
			k := [2]string{id.Namespace, id.Name}
			out[k] = append(out[k], key)
		}
	}
	return out
}

// rekeyLegacy 缓存边的一端是不带环境的旧服务键、新图里没有它而同一个（命名空间，服务名）只有一个带环境的实体时换成那个；否则原样
func rekeyLegacy(g *aiops.DependencyGraph, byName map[[2]string][]string, key string) string {
	if g.Nodes[key] != nil {
		return key
	}
	id, ok := aiops.ParseServiceKey(key)
	if !ok || id.Env != "" {
		return key
	}
	if keys := byName[[2]string{id.Namespace, id.Name}]; len(keys) == 1 {
		return keys[0]
	}
	return key
}
