// dependency_graph.go 依赖图：节点、边、正反两个方向的索引，与沿图追踪、前后比较的结果。

package aiops

import "time"

// ==================== 依赖图类型 ====================

// GraphNode 图节点
type GraphNode struct {
	Key       string            `json:"key"`  // "default/service/api-server"
	Type      string            `json:"type"` // "ingress" | "service" | "pod" | "node"
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// GraphEdge 图边
type GraphEdge struct {
	From   string  `json:"from"`   // source node key
	To     string  `json:"to"`     // target node key
	Type   string  `json:"type"`   // "routes_to" | "calls" | "runs_on" | "selects"（归并用的那一份图另有 "logs_from"）
	Weight float64 `json:"weight"` // 边权重 (默认 1.0)
	// LastSeen calls 边：最后一次见到这个调用的时刻（依赖图管理器按拓扑查到的时刻记，上游沿用旧拓扑不续期）；别的边、改版前存下的图为 nil
	LastSeen *time.Time `json:"lastSeen,omitempty"`
	// Idle calls 边：超过 CallsIdleAfter 没见到这个调用（最近没调用）：图上留着，不参与风险传播；重新见到即恢复
	Idle bool `json:"idle,omitempty"`
}

// CallsIdleAfter 服务之间的调用多久没见到算「最近没调用」（与依赖图管理器保留调用关系的查询窗口是同一个数）
const CallsIdleAfter = 1 * time.Hour

// InUse 这条边算不算在用：最近没调用的 calls 边（Idle）不算。风险传播、按依赖路径归组、被连带对象、因果树、
// 链路追踪都只走在用的边（图的邻接表也只收在用的边，见 RebuildIndex）
func (e *GraphEdge) InUse() bool { return !e.Idle }

// DependencyGraph 依赖图
type DependencyGraph struct {
	ClusterID string                `json:"clusterId"`
	Nodes     map[string]*GraphNode `json:"nodes"`
	Edges     []*GraphEdge          `json:"edges"`
	UpdatedAt time.Time             `json:"updatedAt"`

	// 内部索引（不序列化）
	adjacency map[string][]string `json:"-"` // 正向邻接表: from -> [to...]
	reverse   map[string][]string `json:"-"` // 反向邻接表: to -> [from...]
}

// NewDependencyGraph 创建空依赖图
func NewDependencyGraph(clusterID string) *DependencyGraph {
	return &DependencyGraph{
		ClusterID: clusterID,
		Nodes:     make(map[string]*GraphNode),
		Edges:     make([]*GraphEdge, 0),
		UpdatedAt: time.Now(),
		adjacency: make(map[string][]string),
		reverse:   make(map[string][]string),
	}
}

// AddNode 添加节点
func (g *DependencyGraph) AddNode(key, typ, namespace, name string, metadata map[string]string) {
	if _, exists := g.Nodes[key]; exists {
		return
	}
	g.Nodes[key] = &GraphNode{
		Key:       key,
		Type:      typ,
		Namespace: namespace,
		Name:      name,
		Metadata:  metadata,
	}
}

// AddEdge 添加边
func (g *DependencyGraph) AddEdge(from, to, typ string, weight float64) {
	g.Edges = append(g.Edges, &GraphEdge{
		From:   from,
		To:     to,
		Type:   typ,
		Weight: weight,
	})
}

// RebuildIndex 重建邻接表索引：只收在用的边（GraphEdge.InUse）；边的 Idle 变了要重建
func (g *DependencyGraph) RebuildIndex() {
	g.adjacency = make(map[string][]string)
	g.reverse = make(map[string][]string)
	for _, edge := range g.Edges {
		if !edge.InUse() {
			continue
		}
		g.adjacency[edge.From] = append(g.adjacency[edge.From], edge.To)
		g.reverse[edge.To] = append(g.reverse[edge.To], edge.From)
	}
}

// Adjacency 正向邻接表（只有在用的边）：按依赖路径归组、因果树、链路追踪用
func (g *DependencyGraph) Adjacency() map[string][]string {
	return g.adjacency
}

// Reverse 反向邻接表（只有在用的边）
func (g *DependencyGraph) Reverse() map[string][]string {
	return g.reverse
}

// TraceResult 链路追踪结果
type TraceResult struct {
	Nodes []*GraphNode `json:"nodes"`
	Edges []*GraphEdge `json:"edges"`
	Depth int          `json:"depth"`
}

// DiffResult 图变更结果
type DiffResult struct {
	AddedNodes   []string
	RemovedNodes []string
	AddedEdges   []*GraphEdge
	RemovedEdges []*GraphEdge
}
