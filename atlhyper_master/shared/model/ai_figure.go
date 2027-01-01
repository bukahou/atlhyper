// atlhyper_master_v2/model/ai_figure.go
// 调查回答里的图（AI 工具 show_figure 取好数据，对话以 figure 分段推给前端，并随消息存下）
package model

import "AtlHyper/model_v3/apm"

// 图的种类
const (
	FigureKindChain  = "chain"  // 一起事件的故障链（数据同 /api/v2/aiops/incidents/{id}/chain）
	FigureKindSeries = "series" // 一条曲线（最近 1 小时，每分钟一点）
	FigureKindTrace  = "trace"  // 一条链路的瀑布图（数据同链路详情接口）
	FigureKindAdvice = "advice" // 按条列的建议（工具 list_advice）
)

// Figure 回答里单独的一块（多数是图）：Kind 决定哪一项有值
type Figure struct {
	Kind   string           `json:"kind"`
	Chain  *IncidentChain   `json:"chain,omitempty"`
	Series *FigureSeries    `json:"series,omitempty"`
	Trace  *apm.TraceDetail `json:"trace,omitempty"`
	// Flow 与 Trace 一起：画给人看的每一步（同链路详情页）；以前存下的没有
	Flow   *TraceSteps  `json:"flow,omitempty"`
	Advice []AdviceItem `json:"advice,omitempty"`
}

// AdviceItem 一条建议：依据与没查证过的分开写，看的人分得清哪些是查到的
type AdviceItem struct {
	Action string `json:"action" jsonschema:"做什么，一句话"`
	// Basis 依据；没有为空串，这时 Unchecked 一定有
	Basis string `json:"basis" jsonschema:"依据：这一次查到了什么数据；没有交空串"`
	// Unchecked 哪一点没有查证过；都查证过为空串
	Unchecked string `json:"unchecked" jsonschema:"哪一点没有查证过（如现在设的是多少、默认值是多少、改了会不会有用）；都有数据支持就交空串"`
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
