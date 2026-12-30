package model

import "slices"

// ChainSpread 「怎么传开的」：一处一行、同一条时间轴，每一处只有真的坏着的那一段；另写查过没问题的、没有单独检查过的
type ChainSpread struct {
	// Rows 源头在前，其余按各自开始坏的先后；More 没列出来的还有几处
	Rows []SpreadRow `json:"rows"`
	More int         `json:"more"`
	// Checked 检测过、没有变慢没有出错的；Unchecked 只有曲线、没有单独检测过的（数据库）
	Checked   []SpreadName `json:"checked"`
	Unchecked []SpreadName `json:"unchecked"`
	Marks     []SpreadMark `json:"marks"`
}

// SpreadRow.Role 与 Shape
const (
	SpreadSource  = "source"
	SpreadDragged = "dragged"
	// SpreadTogether 同一分钟一起坏的几处之一：源头还不知道
	SpreadTogether = "together"

	SpreadCurve = "curve" // 画的就是坏掉的那个数
	SpreadBand  = "band"  // 没有逐分钟的数：只画坏着的那一段，写成几句
)

// SpreadRow 一处
type SpreadRow struct {
	// Lane 是链上的哪一环（ChainLane.Key，看证据用）；对不上为空串
	Lane string `json:"lane"`
	Name string `json:"name"`
	Type string `json:"type"`
	// Service 这一处说的是哪个服务，页面照它画图标与颜色；工作负载按同名的服务认，节点、副本、数据库、网址不是服务，为 null
	Service *SpreadService `json:"service"`
	Role    string         `json:"role"`
	// Shape curve / band；Metric、Values、Peak、Usual 是 curve 的：画什么、各格、坏着时最高多少、平时多少（不知道为 null）
	Shape  string       `json:"shape"`
	Metric *ChainMetric `json:"metric"`
	Values []*float64   `json:"values"`
	Peak   *float64     `json:"peak"`
	Usual  *float64     `json:"usual"`
	// From、To 真的坏着的起止（RFC 3339，UTC）；还没好的 To 为 null
	From string  `json:"from"`
	To   *string `json:"to"`
	// Bad 起止之间坏着的各段：中间回到平时好一阵的分开；至少一段
	Bad []SpreadSpan `json:"bad"`
	// LateSeconds 比源头晚多久（早为负）；源头自己为 null
	LateSeconds *int64 `json:"lateSeconds"`
	// Replicas 坏的是副本：要几个、断了几个
	Replicas *SpreadReplicas `json:"replicas"`
	// Failures 从外面打不开的：探测失败了几次；PeakErrorPct 被牵连的：最高有多少请求失败
	Failures     int      `json:"failures"`
	PeakErrorPct *float64 `json:"peakErrorPct"`
	// IncidentID 这一处自己有事件的编号；没有为空串
	IncidentID string `json:"incidentId"`
}

// WithoutPeers 去掉被调方主机的副本（没有链路权限的人；与事件的 blamed 同一条规则）；源头不是那样一处的原样返回
func (c *IncidentChain) WithoutPeers() *IncidentChain {
	i := slices.IndexFunc(c.Lanes, func(l ChainLane) bool { return l.Blamed != nil })
	if i < 0 {
		return c
	}
	cp := *c
	cp.Lanes, cp.Spread.Rows = slices.Clone(c.Lanes), slices.Clone(c.Spread.Rows)
	lane := &cp.Lanes[i]
	lane.Blamed = lane.Blamed.WithoutPeer()
	if lane.Blamed.Name == "" {
		lane.Entity.Name = ""
	}
	for j := range cp.Spread.Rows {
		if row := &cp.Spread.Rows[j]; row.Lane == lane.Key && row.Role == SpreadSource {
			row.Name = lane.Blamed.Shared().Title()
		}
	}
	return &cp
}

// SpreadSpan 坏着的一段；还没好的 To 为 null
type SpreadSpan struct {
	From string  `json:"from"`
	To   *string `json:"to"`
}

// SpreadService 一处是哪个服务；没报环境的 Environment 为空串
type SpreadService struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
}

type SpreadReplicas struct {
	Desired int `json:"desired"`
	Down    int `json:"down"`
	// NewVersionDown 坏的只是没起来的新版本，能用的一个都没少
	NewVersionDown bool `json:"newVersionDown"`
}

type SpreadName struct {
	Lane string `json:"lane"`
	Name string `json:"name"`
}

// 时间轴上标的几个时刻（SpreadMark.Kind）
const (
	SpreadMarkRelease  = "release"
	SpreadMarkFound    = "found"
	SpreadMarkNotified = "notified"
)

type SpreadMark struct {
	Kind string `json:"kind"`
	At   string `json:"at"`
	Name string `json:"name"` // release：哪个对象的发布；其余为空串
}
