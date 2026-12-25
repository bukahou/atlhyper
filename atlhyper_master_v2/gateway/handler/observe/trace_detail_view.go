package observe

import "AtlHyper/model_v3/apm"

// traceDetailView 链路详情页：Agent 的结果加上「这条链路失败了没有」、默认选中的一段、连着重复的几段（判法在 apm 包，页面不另算）
type traceDetailView struct {
	*apm.TraceDetail
	HasError    bool   `json:"hasError"`
	FocusSpanID string `json:"focusSpanId"`
	// Repeats 连着重复的同一种操作，页面合成一行
	Repeats []apm.SpanRun `json:"repeats"`
	// SlowestSpanID 自己花的时间最多的那一段；没有哪一段特别突出时为空串
	SlowestSpanID string `json:"slowestSpanId"`
	// SlowPath 最费时的一条路（事件页默认只画它）
	SlowPath apm.SlowPath `json:"slowPath"`
}

type traceDetailResponse struct {
	Message string          `json:"message"`
	Data    traceDetailView `json:"data"`
}
