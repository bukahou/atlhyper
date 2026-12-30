package command

import "testing"

func TestTraceOperationParams(t *testing.T) {
	op := func(action string, change func(*QueryTracesParams)) QueryTracesParams {
		p := QueryTracesParams{SubAction: action, Service: "checkout", Operation: "POST /orders", TimeWindow: TimeWindow{Since: "15m"}}
		change(&p)
		return p
	}
	keep := func(*QueryTracesParams) {}
	for name, c := range map[string]struct {
		p  QueryTracesParams
		ok bool
	}{
		"分布":         {op(TraceOperationLatency, keep), true},
		"一个个请求":      {op(TraceOperationRequests, func(p *QueryTracesParams) { p.MinDurationMs, p.MaxDurationMs, p.Limit = 10, 20, 5 }), true},
		"只要失败的":      {op(TraceOperationRequests, func(p *QueryTracesParams) { p.FailedOnly = true }), true},
		"没有接口名":      {op(TraceOperationLatency, func(p *QueryTracesParams) { p.Operation = "" }), false},
		"没有服务":       {op(TraceOperationRequests, func(p *QueryTracesParams) { p.Service = "" }), false},
		"分布不能按耗时筛":   {op(TraceOperationLatency, func(p *QueryTracesParams) { p.MinDurationMs = 10 }), false},
		"上限不大于下限":    {op(TraceOperationRequests, func(p *QueryTracesParams) { p.MinDurationMs, p.MaxDurationMs = 20, 20 }), false},
		"一次要得太多":     {op(TraceOperationRequests, func(p *QueryTracesParams) { p.Limit = MaxOperationRequests + 1 }), false},
		"别的子动作不认这两项": {op(TraceListTraces, func(p *QueryTracesParams) { p.FailedOnly = true }), false},
	} {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", name, err)
		}
	}
}
