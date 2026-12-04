// atlhyper_master_v2/model/ai_figure.go
// 调查回答里的图（AI 工具 show_figure 取好数据，对话以 figure 分段推给前端，并随消息存下）
package model

import "AtlHyper/model_v3/apm"

// 图的种类
const (
	FigureKindChain  = "chain"  // 一起事件的故障链（数据同 /api/v2/aiops/incidents/{id}/chain）
	FigureKindSeries = "series" // 一条曲线（最近 1 小时，每分钟一点）
	FigureKindTrace  = "trace"  // 一条链路的瀑布图（数据同链路详情接口）
)

// Figure 一张图：Kind 决定 Chain / Series 哪个有值
type Figure struct {
	Kind   string           `json:"kind"`
	Chain  *IncidentChain   `json:"chain,omitempty"`
	Series *FigureSeries    `json:"series,omitempty"`
	Trace  *apm.TraceDetail `json:"trace,omitempty"`
}

// FigureSeries 一条曲线：画的指标、单位、对象、点
type FigureSeries struct {
	Metric string        `json:"metric"` // node.memory / node.cpu / service.p95 / pod.memory / slo.error_rate
	Unit   string        `json:"unit"`   // percent / ms / bytes
	Entity ChainEntity   `json:"entity"`
	Points []FigurePoint `json:"points"`
}

// FigurePoint 曲线上的一点（UTC 的 RFC 3339）
type FigurePoint struct {
	At    string  `json:"at"`
	Value float64 `json:"value"`
}
