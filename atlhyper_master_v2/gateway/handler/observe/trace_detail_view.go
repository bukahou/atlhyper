package observe

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// traceDetailView 链路详情页：Agent 的结果加上「这条链路失败了没有」、默认选中的一段、画给人看的每一步（判法不在页面里）
type traceDetailView struct {
	*apm.TraceDetail
	HasError    bool             `json:"hasError"`
	FocusSpanID string           `json:"focusSpanId"`
	Flow        model.TraceSteps `json:"flow"`
}

type traceDetailResponse struct {
	Message string          `json:"message"`
	Data    traceDetailView `json:"data"`
}
