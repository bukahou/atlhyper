package model

import "slices"

// ServiceMapBox 依赖图上的一个框：一个应用在一组环境里，框里的每一块、每条线只说这个框的事
type ServiceMapBox struct {
	ID string `json:"id"`
	// Title 应用名；说不出是哪个应用时是命名空间，都没有时为空串
	Title   string `json:"title"`
	Outside bool   `json:"outside"`
	// EnvGroup 哪一组环境；Environments 框里的服务写的环境名（空串 = 没有写）
	EnvGroup     string   `json:"envGroup"`
	Environments []string `json:"environments"`
	// Tone 框里最要紧的一块的颜色；RPS 框里最忙的服务每秒多少请求
	Tone    Tone              `json:"tone"`
	RPS     float64           `json:"rps"`
	Columns int               `json:"columns"`
	Tiles   []ServiceMapTile  `json:"tiles"`
	Links   []ServiceMapBoxed `json:"links"`
}

// ServiceMapTile 框里的一块：指着 ServiceMapView.Nodes 里的一个
type ServiceMapTile struct {
	Key    string `json:"key"`
	NodeID string `json:"nodeId"`
	// Column 从左到右第几列，从 0 起；同一列里要紧的、忙的在前
	Column int `json:"column"`
	// Guest 别的框里的服务，画在这里只为了说明谁调了谁
	Guest bool `json:"guest"`
	// RPS 这个框里的：数据库只算这个框的服务对它的调用；入口说不出来时为 null
	RPS *float64 `json:"rps"`
}

// ServiceMapBoxed 框里的一条线；Edge 是 ServiceMapView.Edges 里的第几条
type ServiceMapBoxed struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Edge   int    `json:"edge"`
	// RPS 每秒多少请求（线的粗细）；说不出来时为 null
	RPS *float64 `json:"rps"`
}

// ServiceMapFocus 只看一组环境时先看哪一块：出问题的第一块，都正常时是排最前的框里最忙的服务
type ServiceMapFocus struct {
	EnvGroup string `json:"envGroup"` // 空串 = 不分环境
	Box      string `json:"box"`
	Tile     string `json:"tile"`
}

// ServiceMapHost 一个 K8s 节点与跑在它上面的服务
type ServiceMapHost struct {
	Node       string   `json:"node"`
	ServiceIDs []string `json:"serviceIds"` // 方块的 id
	Troubled   int      `json:"troubled"`   // 其中状态不是正常（warn / crit）的个数
}

// Within 只留一组环境的框与它们用到的方块、线（线的编号重排）；group 为空时原样
func (m *ServiceMapView) Within(group string) *ServiceMapView {
	if group == "" {
		return m
	}
	out := *m
	out.Nodes, out.Edges, out.Boxes = []ServiceMapNode{}, []ServiceMapEdge{}, []ServiceMapBox{}
	keep, edgeAt := map[string]bool{}, map[int]int{}
	for _, b := range m.Boxes {
		if b.EnvGroup != group {
			continue
		}
		b.Links = slices.Clone(b.Links)
		for i, l := range b.Links {
			at, ok := edgeAt[l.Edge]
			if !ok {
				at = len(out.Edges)
				edgeAt[l.Edge] = at
				out.Edges = append(out.Edges, m.Edges[l.Edge])
			}
			b.Links[i].Edge = at
		}
		for _, t := range b.Tiles {
			keep[t.NodeID] = true
		}
		out.Boxes = append(out.Boxes, b)
	}
	for _, n := range m.Nodes {
		if keep[n.ID] {
			out.Nodes = append(out.Nodes, n)
		}
	}
	return &out
}

// RandomDatabase 库名是随机起的数据库：是哪种数据库、编号的前 8 位
type RandomDatabase struct {
	System string `json:"system"`
	Short  string `json:"short"`
}
